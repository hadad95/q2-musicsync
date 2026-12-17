// q2-musicsync is Music Sync's page on the Q2: it shows what the engine does and says what went wrong.
//
//	q2-musicsync APPFOLDER
//
// The engine is a program of its own, so that its memory is only used while a check or a sync runs.
package main

import (
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"musicsync/settings"
)

const (
	idle        = 5 * time.Minute
	wifiWait    = 15 * time.Second // Smart Wi-Fi needs a few seconds to come back
	pidFile     = "/tmp/q2-musicsync"
	stateFile   = "/tmp/q2-musicsync.state"
	socket      = "/tmp/q2-musicsync.browse.sock"
	libraryFile = "/tmp/q2-musicsync.library" // asks Q2 Pod to update the library; its answer is in .done
)

type app struct {
	dir, card string

	mu      sync.Mutex
	used    time.Time
	run     *run      // the check or sync under way
	asking  *plan     // a sync that waits for a yes
	found   *plan     // what the last check found, until something else is done
	news    [2]string // how the last one ended: a title and a message
	library string    // the library update asked for, until Q2 Pod has done it
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "use: q2-musicsync APPFOLDER")
		os.Exit(2)
	}
	a := &app{dir: os.Args[1], card: filepath.Dir(os.Args[1]), used: time.Now()}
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

// hold asks Q2 Pod to stay out of standby, or lets it.
func (a *app) hold(on bool) {
	text := "hold=0\n"
	if on {
		text = "hold=1\n"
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

func info(title, sub string) row     { return row{"info", "", title, sub, "", ""} }
func act(op, title, sub string) row  { return row{"action", op, title, sub, "", ""} }
func list(op, title, sub string) row { return row{"list", op, title, sub, "", ""} }

var shown = map[string]string{"smb": "SMB", "webdav": "WebDAV", "sftp": "SFTP"}

// answer gives a page's rows, or does what a row asks and says so.
func (a *app) answer(op, _ string) (message string, rows []row) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.used = time.Now()
	s, bad := settings.Read(a.file("settings.ini"))
	switch op {
	case "check", "sync", "agree":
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
			allow, op = a.asking.remove.all(), "sync"
		}
		a.start(op, s, allow)
		return map[string]string{"check": "Checking", "sync": "Starting"}[op], nil
	case "halt": // "stop" means to Q2 Pod that the app is closing, and it would leave the page
		if a.run != nil {
			a.run.stop()
		}
		return "Stopping", nil
	case "cancel":
		a.asking, a.news = nil, [2]string{"Sync cancelled", "Nothing was changed."}
		return "Cancelled", nil
	case "settings":
		return "", settingsPage(s, bad)
	}
	switch {
	case a.run != nil:
		return "refresh", a.run.rows()
	case a.asking != nil:
		return "refresh", a.asking.question(s.CardFolder)
	}
	return "refresh", a.home(s, bad)
}

func (a *app) home(s settings.Settings, bad error) (rows []row) {
	if a.library != "" && strings.HasPrefix(read(libraryFile+".done"), a.library+" ") {
		a.library = ""
	}
	if bad != nil {
		rows = append(rows, info("Check the settings", bad.Error()))
	} else if a.news[0] != "" {
		text := a.news[1]
		if a.library != "" {
			text = strings.TrimSpace(text + " The library updates when the music stops.")
		}
		rows = append(rows, info(a.news[0], text))
	}
	if a.found != nil {
		rows = append(rows, a.found.changes()...)
	}
	from, set := "", "Not set up yet"
	if bad == nil {
		from, set = "From "+s.Address+" by "+shown[s.Method], shown[s.Method]+", "+s.Address
	}
	last := read(a.file("last"))
	if last == "" {
		last = "Never"
	}
	return append(rows,
		act("sync", "Sync now", from),
		act("check", "Check for changes", "Shows what a sync would do"),
		info("Last sync", last),
		list("settings", "Settings", set))
}

func settingsPage(s settings.Settings, bad error) []row {
	or := func(v, none string) string {
		if v == "" {
			return none
		}
		return v
	}
	rows := []row{info("To change these", "Edit .musicsync/settings.ini on the card")}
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
