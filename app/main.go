// q2-musicsync is Music Sync's page on the Q2: it shows what the engine does and says what went wrong.
//
//	q2-musicsync APPFOLDER
//
// The engine is a program of its own, so that its memory is only used while a check or a sync runs.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"musicsync/settings"
)

const (
	idle      = 5 * time.Minute
	wifiWait  = 15 * time.Second // Smart Wi-Fi needs a few seconds to come back
	pidFile   = "/tmp/q2-musicsync"
	stateFile = "/tmp/q2-musicsync.state"
	socket    = "/tmp/q2-musicsync.browse.sock"
)

type app struct {
	dir string

	mu      sync.Mutex
	used    time.Time
	run     *run      // the check or sync under way
	asking  *plan     // a sync that waits for a yes
	found   *plan     // what the last check found, until something else is done
	news    [2]string // how the last one ended: a title and a message
	again   string    // what can be done again after it: check, sync or nothing
	changed bool      // it changed files, so the library is out of date
	turn    int64     // the last press that started something (press)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "use: q2-musicsync APPFOLDER")
		os.Exit(2)
	}
	a := &app{dir: os.Args[1], used: time.Now(), turn: time.Now().UnixMilli()}
	if _, err := os.Stat(a.file("settings.ini")); os.IsNotExist(err) {
		_ = write(a.file("settings.ini"), settings.Template)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		fmt.Fprintln(os.Stderr, serve(socket, a.answer))
		sig <- syscall.SIGTERM
	}()
	a.hold(false)
	tick := time.NewTicker(5 * time.Second)
	for wait := true; wait; {
		select {
		case <-sig:
			wait = false
		case <-tick.C:
			a.mu.Lock()
			wait = a.run != nil || time.Since(a.used) < idle
			a.mu.Unlock()
		}
	}
	a.mu.Lock()
	r := a.run
	a.mu.Unlock()
	if r != nil {
		r.stop()
		select {
		case <-r.ended:
		case <-time.After(2500 * time.Millisecond):
		}
	}
	for _, f := range []string{socket, stateFile, pidFile} {
		os.Remove(f)
	}
}

func (a *app) file(name string) string { return filepath.Join(a.dir, name) }

// write replaces a file whole, so a cut-off write leaves the old one.
func write(path, text string) error {
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	return err
}

func read(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

// hold asks Q2 Pod to stay out of standby and to show bar.png in the status bar, or neither.
func (a *app) hold(on bool) {
	text := "hold=0\nbar=0\n"
	if on {
		text = "hold=1\nbar=1\n"
	}
	_ = write(stateFile, text)
}

// online is whether the Q2 has an address on a network.
func online() bool {
	all, _ := net.InterfaceAddrs()
	for _, addr := range all {
		if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return true
		}
	}
	return false
}

func info(title, sub string) row    { return row{"info", "", title, sub, "", ""} }
func act(op, title, sub string) row { return row{"action", op, title, sub, "", ""} }
func list(op, turn, title, sub string) row {
	return row{"list", op, title, sub, turn, ""}
}

var shown = map[string]string{"smb": "SMB", "webdav": "WebDAV", "sftp": "SFTP"}

// answer gives a page's rows, or does what a row asks.
//
// Sync now and Check for changes open a page, which Q2 Pod asks for again every 2 s and on the way back to it. So
// that only a press starts something, their rows carry a number: one above turn starts, any other only shows.
func (a *app) answer(op, arg string) (message string, rows []row) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.used = time.Now()
	s, bad := settings.Read(a.file("settings.ini"))
	switch op {
	case "sync", "check":
		if bad != nil && a.run == nil {
			return "refresh", []row{info("Check the settings", bad.Error())}
		}
		if arg == a.next() {
			a.start(op, s, -1)
		}
		return "refresh", a.status(s)
	case "dosync", "docheck", "agree": // rows on that page, which stays open
		switch {
		case a.run != nil:
			return "Already running", nil
		case bad != nil:
			return bad.Error(), nil
		case op == "agree" && a.asking == nil:
			return "Nothing to confirm", nil
		}
		allow := -1
		if op == "agree" {
			allow = a.asking.remove.all()
		}
		what := "sync"
		if op == "docheck" {
			what = "check"
		}
		a.start(what, s, allow)
		return "", nil
	case "halt": // "stop" means to Q2 Pod that the app is closing, and it would leave the page
		if a.run != nil {
			a.run.stop()
		}
		return "", nil
	case "busy":
		switch {
		case a.run == nil:
			return "It has just finished. Press again.", nil
		case a.run.what == "check":
			return "A check is running", nil
		}
		return "A sync is running", nil
	case "cancel":
		if a.asking != nil {
			a.asking, a.news, a.again = nil, [2]string{"Sync cancelled", "Nothing was changed."}, ""
		}
		return "", nil
	case "settings":
		return "", a.settingsPage(s, bad)
	}
	return "refresh", a.home(s, bad)
}

// next is the number of a press that starts something. While a check or a sync runs there is none: a press shows it.
func (a *app) next() string {
	if a.run != nil {
		return ""
	}
	return strconv.FormatInt(a.turn+1, 10)
}

// status is the page of a check or a sync, from connecting to how it ended.
func (a *app) status(s settings.Settings) (rows []row) {
	switch {
	case a.run != nil:
		return a.run.rows()
	case a.asking != nil:
		return a.asking.question(s.CardFolder)
	case a.found != nil:
		rows = a.found.changes()
		if a.found.any() {
			rows = append(rows, act("dosync", "Sync now", "From "+s.Address+" by "+shown[s.Method]))
		}
		return rows
	case a.news[0] == "": // the app was closed meanwhile
		return []row{info("Last sync", a.last()), act("dosync", "Sync now", "")}
	}
	rows = []row{info(a.news[0], a.news[1])}
	if a.changed {
		rows = append(rows, info("Update your library", "Library > Update Library shows the changes"))
	}
	switch a.again {
	case "sync":
		rows = append(rows, act("dosync", "Sync again", ""))
	case "check":
		rows = append(rows, act("docheck", "Check again", ""))
	}
	return rows
}

func (a *app) last() string {
	if last := read(a.file("last")); last != "" {
		return last
	}
	return "Never"
}

// home is the first page. Its rows never change places: only their second lines do.
func (a *app) home(s settings.Settings, bad error) []row {
	sync, check := "From "+s.Address+" by "+shown[s.Method], "Shows what a sync would do"
	set := shown[s.Method] + ", " + s.Address
	switch {
	case a.run != nil && a.run.what == "check":
		check = a.run.brief()
	case a.run != nil:
		sync = a.run.brief()
	case errors.Is(bad, settings.ErrNotSetUp):
		sync, set = "Not set up yet", "Not set up yet"
	case bad != nil:
		sync, set = "The settings need fixing", "Need fixing"
	case a.asking != nil:
		sync = "Waiting for your answer"
	}
	press := a.next()
	if a.asking != nil {
		press = "" // the question again, not a new sync
	}
	syncRow, checkRow := list("sync", press, "Sync now", sync), list("check", a.next(), "Check for changes", check)
	if a.run != nil { // one opens the page of what runs, the other only says that it runs
		if a.run.what == "check" {
			syncRow = act("busy", syncRow.title, sync)
		} else {
			checkRow = act("busy", checkRow.title, check)
		}
	}
	return []row{
		syncRow,
		checkRow,
		info("Last sync", a.last()),
		list("settings", "", "Settings (read-only)", set),
	}
}

func (a *app) settingsPage(s settings.Settings, bad error) []row {
	or := func(v, none string) string {
		if v == "" {
			return none
		}
		return v
	}
	rows := []row{info("To change these", "Edit "+settings.OnCard(a.file("settings.ini"))+" on the card")}
	if bad != nil {
		return append(rows, info("Check the settings", bad.Error()))
	}
	password := "None"
	if s.Password != "" {
		password = "***"
	}
	return append(rows,
		info("Method", shown[s.Method]),
		info("Address", s.Address),
		info("Port", s.Port),
		info("User", or(s.User, "None")),
		info("Password", password),
		info("Folder on the computer", or(s.Folder, "All it shares")),
		info("Folder on the card", s.CardFolder))
}
