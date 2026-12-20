package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"musicsync/settings"
)

// count is files of one kind. All but the songs are called other files.
type count struct{ songs, other int }

func (c count) all() int { return c.songs + c.other }

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + one + "s"
}

func (c count) String() string {
	switch {
	case c.other == 0:
		return plural(c.songs, "song")
	case c.songs == 0:
		return plural(c.other, "other file")
	}
	return plural(c.songs, "song") + " and " + plural(c.other, "other file")
}

// size is bytes as the Q2 shows them.
func size(b int64) string {
	if b < 1<<30 {
		return fmt.Sprintf("%d MB", (b+1<<20-1)>>20)
	}
	return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
}

// plan is what the engine's check found.
type plan struct {
	add, replace, remove count
	same                 int
	bytes                int64
	first                bool // the card's folder was never synced, and holds files
}

// files is how many are copied, and what to call them.
func (p *plan) files() (int, string) {
	n := p.add.all() + p.replace.all()
	if p.add.other+p.replace.other > 0 {
		return n, "files"
	}
	return n, "songs"
}

// any is whether a sync would change anything.
func (p *plan) any() bool { return p.add.all()+p.replace.all()+p.remove.all() > 0 }

func (p *plan) changes() (rows []row) {
	if p.add.all() > 0 {
		rows = append(rows, info(p.add.String()+" to add", ""))
	}
	if p.replace.all() > 0 {
		rows = append(rows, info(p.replace.String()+" to replace", ""))
	}
	if len(rows) > 0 {
		rows[len(rows)-1].subtitle = size(p.bytes) + " to copy"
	}
	if p.remove.all() > 0 {
		rows = append(rows, info(p.remove.String()+" to remove", "No longer in your music folder"))
	}
	if len(rows) == 0 {
		rows = append(rows, info("Your card is up to date", ""))
	}
	return rows
}

func (p *plan) question(folder string) []row {
	yes := act("agree", "Sync", "")
	if p.remove.all() > 0 {
		yes.title = "Remove and sync"
	}
	no := act("cancel", "Cancel", "Nothing is changed")
	if p.first {
		return append(append([]row{info("Sync into "+folder+"?", "It already holds files. It becomes an exact copy of your music folder.")},
			p.changes()...), yes, no)
	}
	return []row{info("Remove "+p.remove.String()+"?", "They are no longer in your music folder."), yes, no}
}

// run is one run of the engine.
type run struct {
	what  string
	s     settings.Settings
	ended chan bool

	mu      sync.Mutex
	phase   string
	plan    *plan
	copying bool
	done    int
	bytes   int64
	song    string
	stopped bool
	engine  *os.Process
}

func (r *run) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return
	}
	r.stopped = true
	if e := r.engine; e != nil {
		_ = e.Signal(os.Interrupt)
		time.AfterFunc(1500*time.Millisecond, func() { _ = e.Kill() }) // the next sync tidies up
	}
}

func (r *run) isStopped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopped
}

func (r *run) rows() []row {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return []row{info("Stopping", "")}
	}
	if !r.copying {
		return []row{info(r.phase, r.s.Address), act("halt", "Stop", "Nothing was changed yet")}
	}
	n, files := r.plan.files()
	rows := []row{{"progress", "", fmt.Sprintf("%d of %d %s", min(r.done, n), n, files),
		size(max(r.plan.bytes-r.bytes, 0)) + " left", "", strconv.FormatInt(r.bytes*1000/max(r.plan.bytes, 1), 10)}}
	if r.song != "" {
		rows = append(rows, info("Now copying", r.song))
	}
	return append(rows, act("halt", "Stop sync", "Songs already copied are kept"))
}

// brief is the run in one line, for the first page.
func (r *run) brief() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.stopped:
		return "Stopping"
	case !r.copying:
		return r.phase
	}
	n, files := r.plan.files()
	return fmt.Sprintf("%d of %d %s", min(r.done, n), n, files)
}

// start begins a check or a sync, unless one is under way: two would write the same files. a.mu is held.
func (a *app) start(what string, s settings.Settings, allow int) {
	if a.run != nil {
		return
	}
	a.asking, a.found, a.news, a.changed, a.again = nil, nil, [2]string{}, false, ""
	a.turn++
	r := &run{what: what, s: s, ended: make(chan bool), phase: "Connecting"}
	a.run = r
	a.hold(true)
	go func() {
		how, values := a.engine(r, allow)
		a.finish(r, how, values)
		close(r.ended)
	}()
}

// args is what the engine is started with.
func (a *app) args(r *run, allow int) []string {
	args := []string{r.what, "-allow", strconv.Itoa(allow)}
	if read(a.file("synced")) != r.s.CardFolder {
		args = append(args, "-first")
	}
	return append(args, a.file("settings.ini"), settings.Card)
}

// engine runs the engine, follows what it says and returns how it ended.
func (a *app) engine(r *run, allow int) (how string, values []int64) {
	for end := time.Now().Add(wifiWait); !online(); time.Sleep(500 * time.Millisecond) {
		if r.isStopped() {
			return "stopped", nil
		}
		if time.Now().After(end) {
			return "wifi", nil
		}
	}
	cmd := exec.Command(a.file("engine"), a.args(r, allow)...)
	sayings, err := cmd.StdoutPipe()
	if err != nil {
		return "broken", nil
	}
	if f, err := os.Create(a.file("sync.log")); err == nil {
		defer f.Close()
		fmt.Fprintln(f, r.what, time.Now().Format("2006-01-02 15:04:05"), "by", r.s.Method)
		cmd.Stderr = f
		sayings = struct {
			io.Reader
			io.Closer
		}{io.TeeReader(sayings, dropNow{f}), sayings}
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return "stopped", nil
	}
	err = cmd.Start()
	r.engine = cmd.Process
	r.mu.Unlock()
	if err != nil {
		return "broken", nil
	}
	// if memory runs out the engine goes first, not the player
	_ = os.WriteFile(fmt.Sprintf("/proc/%d/oom_score_adj", cmd.Process.Pid), []byte("1000"), 0)
	how = "broken"
	for lines := bufio.NewScanner(sayings); lines.Scan(); {
		f := strings.Split(lines.Text(), "\t")
		n := make([]int64, len(f))
		for i := range f {
			n[i], _ = strconv.ParseInt(f[i], 10, 64)
		}
		r.mu.Lock()
		switch {
		case f[0] == "plan" && len(f) == 9:
			r.plan = &plan{count{int(n[1]), int(n[2])}, count{int(n[3]), int(n[4])}, count{int(n[5]), int(n[6])}, int(n[7]), n[8], false}
		case f[0] == "checking":
			r.phase = "Checking for changes"
		case f[0] == "copying":
			r.copying = true
			_ = write(a.file("synced"), r.s.CardFolder) // from now on its files are this app's
		case f[0] == "now" && len(f) == 4:
			r.done, r.bytes, r.song = int(n[1]), n[2], f[3]
		case f[0] == "end" && len(f) > 1:
			how, values = f[1], n[2:]
		}
		r.mu.Unlock()
	}
	_ = cmd.Wait()
	if how == "broken" && r.isStopped() {
		return "stopped", []int64{int64(r.done), 0}
	}
	return how, values
}

// dropNow keeps the engine's progress lines out of the log. Each write is one or more whole lines, or the log has
// a few more.
type dropNow struct{ f *os.File }

func (d dropNow) Write(b []byte) (int, error) {
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if !strings.HasPrefix(line, "now\t") {
			_, _ = d.f.WriteString(line)
		}
	}
	return len(b), nil
}

// finish turns how the engine ended into words.
func (a *app) finish(r *run, how string, values []int64) {
	value := func(i int) int64 {
		if i < len(values) {
			return values[i]
		}
		return 0
	}
	p := r.plan
	if p == nil {
		p = &plan{}
	}
	n, files := p.files()
	copied, changed := value(0), false
	so := fmt.Sprintf("after %d of %d %s", copied, n, files)

	a.mu.Lock()
	defer a.mu.Unlock()
	title, text, last := "Sync stopped", "", ""
	if r.what == "check" {
		title = "Check stopped"
	}
	const unchanged = " Nothing was changed."
	switch how {
	case "checked":
		title, a.found = "", p
	case "askfirst", "askremove":
		p.first = how == "askfirst"
		title, a.asking = "", p
	case "synced":
		title, changed = "Sync finished", n > 0 || value(1) > 0
		var parts []string
		for _, c := range []struct {
			n    int
			what string
		}{{p.add.all(), "added"}, {p.replace.all(), "replaced"}, {p.remove.all(), "removed"}} {
			if c.n > 0 {
				parts = append(parts, fmt.Sprint(c.n, " ", c.what))
			}
		}
		last = strings.Join(parts, ", ")
		if last == "" {
			last = "nothing to change"
			title, text = "Your card is up to date", ""
		} else {
			text = last + "."
		}
	case "stopped":
		text = "Nothing was changed."
		if r.copying {
			text, last, changed = "Stopped "+so+". Sync again to continue.", "stopped "+so, copied+value(1) > 0
		}
	case "lost":
		text, last, changed = "Connection lost "+so+". Sync again to continue.", "connection lost "+so, copied > 0
	case "full":
		text, last, changed = "The card is full "+so+". Make room and sync again.", "card full "+so, copied > 0
	case "errors":
		what := "can't be copied or removed"
		text = plural(int(max(value(2), 1)), "file") + " " + what + ". Details are in " + settings.OnCard(a.file("sync.log")) + "."
		last, changed = "some files "+what, copied+value(1) > 0
	case "wifi":
		text = "Wi-Fi is off. Turn it on and try again."
	case "noanswer":
		text = r.s.Address + " doesn't answer. Check that the computer is on and sharing."
	case "login":
		text = "The user name or password is wrong. Check them in settings.ini."
	case "unsupported":
		text = "This build doesn't include " + shown[r.s.Method] + ". Install the full Music Sync app."
	case "refused":
		text = "The computer doesn't let " + r.s.User + " read the music folder." + unchanged
	case "empty":
		text = "The music folder is empty or missing on the computer." + unchanged
	case "space":
		text = "The card needs " + size(value(0)) + " more free space." + unchanged
	case "card":
		text = "The card can't be read." + unchanged
	case "odd":
		text = r.s.Address + " answers, but not as expected. Check the method and port in settings.ini."
	default:
		text = "The sync ended early, perhaps for lack of memory. Restart the Q2 and sync again."
		if r.copying {
			last, changed = "ended early", true
		}
	}
	a.news, a.changed = [2]string{title, text}, changed
	if title == "Sync stopped" || title == "Check stopped" {
		a.again = r.what
	}
	if last == "" && r.what == "sync" && how != "stopped" && a.asking == nil {
		last, _, _ = strings.Cut(text, ". ") // why nothing was copied
		last = strings.TrimSuffix(last, ".")
	}
	if last != "" {
		_ = write(a.file("last"), time.Now().Format("2 Jan, 15:04: ")+last)
	}
	a.run, a.used = nil, time.Now()
	a.hold(false)
}
