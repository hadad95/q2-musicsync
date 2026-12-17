// Engine: makes a folder on the Q2's card an exact copy of the source. The source is only read.
//
//	engine check|sync [-remove] SETTINGS.INI CARD
//
// check says what a sync would do. sync does it, but stops before a large removal unless -remove is given.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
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
	"github.com/rclone/rclone/fs/sync"
)

const (
	askFiles   = 20 // more removals than this,
	askPercent = 10 // and more than this share of the card's files: ask first
)

type plan struct {
	add, replace, remove, same int
	bytes                      int64
}

func main() {
	log.SetOutput(io.Discard)
	args := os.Args[1:]
	remove := len(args) == 4 && args[1] == "-remove"
	if remove {
		args = append(args[:1], args[2:]...)
	}
	if len(args) != 3 || args[0] != "check" && args[0] != "sync" {
		fail("use: engine check|sync [-remove] settings.ini card")
	}
	s, err := readSettings(args[1])
	if err != nil {
		fail(err.Error())
	}
	ctx := configure()
	src, err := fs.NewFs(ctx, s.remote())
	if err != nil {
		fail("Can't open the source: " + err.Error())
	}
	dst, err := fs.NewFs(ctx, s.card(args[2]))
	if err != nil {
		fail("Can't open the card: " + err.Error())
	}

	p, err := check(ctx, dst, src)
	report("check")
	if err != nil {
		fail("The check failed. Nothing was changed. " + err.Error())
	}
	fmt.Printf("add %d, replace %d, remove %d, same %d, copy %d MB\n", p.add, p.replace, p.remove, p.same, p.bytes>>20)
	onCard := p.replace + p.remove + p.same
	switch {
	case p.add+p.replace+p.same == 0:
		fail("The music folder is empty or missing on the computer. Nothing was changed.")
	case args[0] == "check":
		return
	case !remove && p.remove > askFiles && p.remove*100 > onCard*askPercent:
		fail(fmt.Sprintf("%d files would be removed from the card. Nothing was changed. Use -remove to allow it.", p.remove))
	}
	if free := freeBytes(args[2]); p.bytes > free {
		fail(fmt.Sprintf("The card needs %d MB more free space. Nothing was changed.", (p.bytes-free)>>20+1))
	}
	done := make(chan bool)
	go progress(ctx, p, done)
	err = sync.Sync(ctx, dst, src, false)
	close(done)
	report("sync")
	if err != nil {
		fail("The sync stopped. " + err.Error())
	}
	// the check's counts: rclone's own also count each rename on the card, several times over
	fmt.Printf("Sync finished. Added %d, replaced %d, removed %d.\n", p.add, p.replace, p.remove)
}

// configure sets rclone for the least memory, then the least processor use.
func configure() context.Context {
	ctx := context.Background()
	ci := fs.GetConfig(ctx)
	ci.LogLevel = fs.LogLevelEmergency
	ci.Transfers, ci.Checkers, ci.BufferSize, ci.MultiThreadStreams, ci.UseMmap = 1, 1, 0, 0, true
	ci.DeleteMode = fs.DeleteModeAfter
	ci.FixCase = true
	ci.LowLevelRetries = 3
	ci.ConnectTimeout, ci.Timeout = fs.Duration(10*time.Second), fs.Duration(30*time.Second)
	// FAT keeps even seconds and local time, so a clock change moves every date by an hour
	ci.ModifyWindow = fs.Duration(time.Hour + 2*time.Second)
	fi := filter.GetConfig(ctx)
	for _, rule := range []string{"- .DS_Store", "- ._*", "- Thumbs.db", "- desktop.ini", "- .*/**"} {
		if err := fi.AddRule(rule); err != nil {
			fail(err.Error())
		}
	}
	return ctx
}

// check lists both sides and counts what a sync would do, changing nothing.
func check(ctx context.Context, dst, src fs.Fs) (p plan, err error) {
	ctx, ci := fs.AddConfig(accounting.WithStatsGroup(ctx, "check"))
	ci.DryRun = true
	var mu gosync.Mutex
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
			p.add++
			p.bytes += entry.Size()
		case operations.Differ:
			p.replace++
			p.bytes += entry.Size()
		case operations.MissingOnSrc:
			p.remove++
		case operations.Match:
			p.same++
		}
	})
	err = sync.Sync(ctx, dst, src, false)
	return p, err
}

func progress(ctx context.Context, p plan, done chan bool) {
	st, start := accounting.Stats(ctx), time.Now()
	for {
		select {
		case <-done:
			return
		case <-time.After(10 * time.Second):
			mb := float64(st.GetBytes()) / (1 << 20)
			fmt.Printf("%d of %d files, %.0f of %d MB, %.1f MB/s, %s\n", min(st.GetTransfers(), int64(p.add+p.replace)), p.add+p.replace, mb, p.bytes>>20,
				mb/time.Since(start).Seconds(), field("/proc/meminfo", "MemAvailable:"))
		}
	}
}

var began, lastCPU = time.Now(), time.Duration(0)

// report prints the time, processor time and memory used since the last report.
func report(what string) {
	var u syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	cpu := time.Duration(u.Utime.Nano() + u.Stime.Nano())
	fmt.Printf("%s: %.1f s, processor %.1f s, peak memory %s, private now %s\n", what, time.Since(began).Seconds(),
		(cpu - lastCPU).Seconds(), field("/proc/self/status", "VmHWM:"), field("/proc/self/status", "RssAnon:"))
	began, lastCPU = time.Now(), cpu
}

func field(file, name string) string {
	data, _ := os.ReadFile(file)
	_, rest, _ := strings.Cut(string(data), name)
	line, _, _ := strings.Cut(rest, "\n")
	return name + " " + strings.TrimSpace(line)
}

func freeBytes(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

func fail(why string) {
	fmt.Println(why)
	os.Exit(1)
}
