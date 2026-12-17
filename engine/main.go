// Engine: makes a folder on the Q2's card an exact copy of the source. The source is only read.
//
//	engine check|sync [-first] [-allow N] SETTINGS.INI CARD
//
// check says what a sync would do. sync does it, but changes nothing and says so when the card's folder
// holds files before its first sync (-first), or when many files would be removed. -allow N agrees to
// both, for up to N removals. A TERM stops it.
//
// It tells the app what happens in lines of fields separated by tabs:
//
//	checking
//	plan  songs and other files to add, to replace and to remove (6 numbers), files already there, bytes to copy
//	copying
//	now   files copied, bytes copied, the file being copied
//	end   how it ended, then numbers that belong to it
//
// Details for sync.log go to the error output.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path"
	"strings"
	gosync "sync"
	"syscall"
	"time"

	_ "github.com/rclone/rclone/backend/local"
	_ "github.com/rclone/rclone/backend/sftp"
	_ "github.com/rclone/rclone/backend/smb"
	_ "github.com/rclone/rclone/backend/webdav"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/filter"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/fs/rc"
	"github.com/rclone/rclone/fs/sync"

	"musicsync/settings"
)

const (
	askFiles   = 20 // more removals than this,
	askPercent = 10 // and more than this share of the card's files: ask first
)

// count is files of one kind: songs, and everything else, such as covers.
type count struct{ songs, other int }

func (c count) all() int { return c.songs + c.other }

func (c *count) add(name string) {
	switch strings.ToLower(path.Ext(name)) {
	case ".mp3", ".flac", ".m4a", ".aac", ".ogg", ".opus", ".wav", ".wma", ".aif", ".aiff", ".ape", ".alac",
		".dsf", ".dff", ".iso", ".mp2", ".mpc", ".wv", ".oga", ".m4b", ".tta", ".dts", ".mka":
		c.songs++
	default:
		c.other++
	}
}

type plan struct {
	add, replace, remove count
	same                 int
	bytes                int64    // to copy
	room                 int64    // the card needs at most, as files are removed last
	gone                 []string // card paths to remove after copying
}

func main() {
	log.SetOutput(os.Stderr)
	first := flag.Bool("first", false, "the card's folder was never synced")
	allow := flag.Int("allow", -1, "remove up to this many files without asking")
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	what := os.Args[1]
	_ = flag.CommandLine.Parse(os.Args[2:])
	if flag.NArg() != 2 || what != "check" && what != "sync" {
		fmt.Fprintln(os.Stderr, "use: engine check|sync [-first] [-allow N] settings.ini card")
		os.Exit(2)
	}
	root := flag.Arg(1)
	s, err := settings.Read(flag.Arg(0))
	if err != nil {
		end(err, "settings")
	}
	ctx, cancel := signal.NotifyContext(configure(s), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	ctx, giveUp := context.WithCancelCause(ctx)

	if err := answers(ctx, s); err != nil {
		end(err, "noanswer")
	}
	src, err := fs.NewFs(ctx, remote(s))
	if err != nil {
		end(err, whyNot(ctx, s, err))
	}
	dst, err := fs.NewFs(ctx, card(s, root))
	if err != nil {
		end(err, "card")
	}
	say("checking")
	checked := make(chan bool)
	go watch(ctx, s, checked, func() { giveUp(errLost) }, "noanswer")
	p, err := check(ctx, dst, src, root, what == "sync")
	close(checked)
	report("check")
	switch {
	case context.Cause(ctx) == errLost:
		end(err, "noanswer")
	case ctx.Err() != nil:
		end(nil, "stopped", 0, 0)
	case err != nil:
		end(err, whyNot(ctx, s, err))
	}
	say("plan", p.add.songs, p.add.other, p.replace.songs, p.replace.other, p.remove.songs, p.remove.other, p.same, p.bytes)
	remove, onCard := p.remove.all(), p.replace.all()+p.remove.all()+p.same
	switch free := freeBytes(root); {
	case p.add.all()+p.replace.all()+p.same == 0:
		end(nil, "empty")
	case what == "check":
		end(nil, "checked")
	case *first && onCard > 0 && remove > *allow:
		end(nil, "askfirst")
	case remove > askFiles && remove*100 > onCard*askPercent && remove > *allow:
		end(nil, "askremove")
	case p.room > free:
		end(nil, "space", p.room-free)
	}
	say("copying")
	done := make(chan bool)
	go progress(ctx, done)
	go watch(ctx, s, done, func() { giveUp(errLost) }, "lost")
	// Copying and removing are apart: only files the check found gone are removed, and only once every
	// copy worked. A source that vanishes after the check can't empty the card.
	err = sync.CopyDir(ctx, dst, src, false)
	close(done)
	copied := accounting.Stats(ctx).GetTransfers()
	removed := 0
	if err == nil && ctx.Err() == nil {
		removed, err = clean(ctx, dst, p.gone)
	}
	report("sync")
	switch {
	case context.Cause(ctx) == errLost:
		end(err, "lost", copied, removed)
	case ctx.Err() != nil:
		end(nil, "stopped", copied, removed)
	case err != nil && (errors.Is(err, syscall.ENOSPC) || strings.Contains(err.Error(), "disk space")):
		end(err, "full", copied, removed)
	case err != nil && answers(ctx, s) != nil:
		end(err, "lost", copied, removed)
	case err != nil:
		end(err, "errors", copied, removed, accounting.Stats(ctx).GetErrors())
	}
	end(nil, "synced", copied, removed)
}

// say tells the app something.
func say(what string, values ...any) {
	for _, v := range values {
		what += "\t" + strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(fmt.Sprint(v))
	}
	fmt.Println(what)
}

var ending gosync.Mutex // only one end is said

// end says how it ended, with the cause in sync.log, and exits.
func end(cause error, how string, values ...any) {
	ending.Lock()
	if cause != nil {
		log.Print(how, ": ", cause)
	}
	say("end", append([]any{how}, values...)...)
	os.Exit(0)
}

// answers is whether the computer takes a connection.
func answers(ctx context.Context, s settings.Settings) error {
	c, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(s.Address, s.Port))
	if err == nil {
		c.Close()
	}
	return err
}

var errLost = errors.New("the computer stopped answering")

const (
	quiet = 5 * time.Second         // nothing arrived for this long: see if the computer still answers
	stuck = time.Minute             // nothing moved for this long: give up even if it answers
	grace = 1500 * time.Millisecond // for rclone to remove the unfinished song
)

// watch gives up once nothing arrives and the computer doesn't answer. Left alone, rclone waits for each try of each
// song that is left, as most firewalls ignore a closed port instead of refusing it.
func watch(ctx context.Context, s settings.Settings, done chan bool, giveUp func(), how string) {
	again := 15 * time.Second
	if s.Method == "sftp" {
		again = 30 * time.Second // SSH servers may block an address that connects often without a login
	}
	st := accounting.Stats(ctx)
	moved := func() int64 { return st.GetBytes() + st.GetTransfers() + st.GetChecks() }
	last, since, next := moved(), time.Now(), time.Now().Add(quiet)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if now := moved(); now != last {
			last, since, next = now, time.Now(), time.Now().Add(quiet)
			continue
		}
		if time.Now().Before(next) {
			continue
		}
		err := answers(ctx, s)
		next = time.Now().Add(again)
		if err == nil && how == "lost" && time.Since(since) > stuck {
			err = errors.New("it answers, but sends nothing")
		}
		if err == nil || ctx.Err() != nil || moved() != last {
			continue
		}
		giveUp()
		select {
		case <-done: // the rest of the engine says how it ended
		case <-time.After(grace): // it is stuck; the next sync removes what it leaves
			end(err, how, st.GetTransfers(), 0)
		}
		return
	}
}

// whyNot is why the source can't be read: the computer is gone, or it refuses.
func whyNot(ctx context.Context, s settings.Settings, err error) string {
	text := strings.ToLower(err.Error())
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(text, p) {
				return true
			}
		}
		return false
	}
	switch {
	case ctx.Err() != nil:
		return "stopped"
	case answers(ctx, s) != nil:
		return "noanswer"
	case has("unable to authenticate", "401 ", "unauthorized", "logon", "password", "account"):
		return "login"
	case errors.Is(err, fs.ErrorDirNotFound), errors.Is(err, fs.ErrorIsFile), errors.Is(err, os.ErrNotExist),
		has("not found", "bad network name", "network name cannot be found", "no such file", "does not exist"):
		return "empty"
	case has("access is denied", "access denied", "permission denied", "403 "):
		return "refused"
	}
	return "odd"
}

// configure sets rclone for the least memory, then the least processor use.
func configure(s settings.Settings) context.Context {
	ctx := context.Background()
	ci := fs.GetConfig(ctx)
	ci.LogLevel = fs.LogLevelError
	ci.Transfers, ci.Checkers, ci.BufferSize, ci.MultiThreadStreams, ci.UseMmap = 1, 1, 0, 0, true
	ci.MaxBacklog = 32                   // keep the next few files ready for the one transfer
	accounting.MaxCompletedTransfers = 0 // progress only needs totals and the current file
	if s.Method == "smb" {
		ci.BufferSize = fs.Mebi // one buffer keeps SMB reads large
	}
	ci.FixCase = true
	ci.LowLevelRetries = 3
	ci.ConnectTimeout, ci.Timeout = fs.Duration(10*time.Second), fs.Duration(30*time.Second)
	// FAT keeps even seconds and local time, so a clock change moves every date by an hour
	ci.ModifyWindow = fs.Duration(time.Hour + 2*time.Second)
	fi := filter.GetConfig(ctx)
	for _, rule := range []string{"- .DS_Store", "- ._*", "- Thumbs.db", "- desktop.ini", "- .*/**"} {
		if err := fi.AddRule(rule); err != nil {
			end(err, "odd")
		}
	}
	return ctx
}

// check lists both sides and counts what a sync would do, changing nothing.
func check(ctx context.Context, dst, src fs.Fs, root string, keepGone bool) (p plan, err error) {
	ctx, ci := fs.AddConfig(accounting.WithStatsGroup(ctx, "check"))
	ci.DryRun = true
	ci.LogLevel = fs.LogLevelError
	unit := blockSize(root)
	size := func(e fs.DirEntry) int64 { return (e.Size() + unit - 1) / unit * unit }
	var mu gosync.Mutex
	var largest int64
	ctx = operations.WithLogger(ctx, func(_ context.Context, what operations.Sigil, from, to fs.DirEntry, _ error) {
		entry := from
		if entry == nil {
			entry = to
		}
		if _, file := entry.(fs.ObjectInfo); !file {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch what {
		case operations.MissingOnDst:
			p.add.add(entry.Remote())
			p.bytes += entry.Size()
			p.room += size(entry)
		case operations.Differ:
			p.replace.add(entry.Remote())
			p.bytes += entry.Size()
			// the old file goes once the new one is complete
			p.room += max(0, size(from)-size(to))
			largest = max(largest, size(from))
		case operations.MissingOnSrc:
			name := to.Remote()
			if keepGone {
				p.gone = append(p.gone, name)
			}
			if !leftover(name) {
				p.remove.add(name)
			}
		case operations.Match:
			p.same++
		}
	})
	// With a logger CopyDir also reports files only on the card. Sync would
	// keep a second list of them for its own deletion pass, even in a dry run.
	err = sync.CopyDir(ctx, dst, src, false)
	p.room += largest
	return p, err
}

// leftover is whether a file is an unfinished copy, left by a sync that was cut off. They are removed without being counted.
func leftover(name string) bool { return strings.HasSuffix(name, ".partial") }

// clean removes files, then the folders that are empty without them.
func clean(ctx context.Context, dst fs.Fs, gone []string) (removed int, err error) {
	folders := map[string]bool{}
	for _, name := range gone {
		if ctx.Err() != nil {
			return removed, ctx.Err()
		}
		o, e := dst.NewObject(ctx, name)
		if e == nil {
			e = o.Remove(ctx)
		}
		if e != nil {
			log.Print("can't remove ", name, ": ", e)
			err = e
			continue
		}
		if !leftover(name) {
			removed++
		}
		folders[path.Dir(name)] = true
	}
	for dir := range folders {
		// a folder that still holds something refuses, and so do the ones above it
		for ; dir != "." && dst.Rmdir(ctx, dir) == nil; dir = path.Dir(dir) {
		}
	}
	return removed, err
}

func progress(ctx context.Context, done chan bool) {
	st := accounting.Stats(ctx)
	for {
		select {
		case <-done:
			return
		case <-time.After(time.Second):
			name := ""
			if all, err := st.RemoteStats(false); err == nil {
				if now, ok := all["transferring"].([]rc.Params); ok && len(now) > 0 {
					name = fmt.Sprint(now[0]["name"])
				}
			}
			say("now", st.GetTransfers(), st.GetBytes(), path.Base(name))
		}
	}
}

var began, lastCPU = time.Now(), time.Duration(0)

// report logs the time, processor time and memory used since the last report.
func report(what string) {
	var u syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	cpu := time.Duration(u.Utime.Nano() + u.Stime.Nano())
	log.Printf("%s: %.1f s, processor %.1f s, most memory %d kB", what, time.Since(began).Seconds(), (cpu - lastCPU).Seconds(), u.Maxrss)
	began, lastCPU = time.Now(), cpu
}

func freeBytes(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// blockSize is what a file's size is rounded up to on the card.
func blockSize(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil || st.Bsize < 1 {
		return 1
	}
	return int64(st.Bsize)
}
