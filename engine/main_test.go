package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rclone/rclone/fs"

	"musicsync/settings"
)

func TestOnlySyncKeepsTheFilesToRemove(t *testing.T) {
	root, music := t.TempDir(), t.TempDir()
	ctx := t.Context()
	src, err := fs.NewFs(ctx, music)
	if err != nil {
		t.Fatal(err)
	}
	dst, err := fs.NewFs(ctx, card(settings.Settings{CardFolder: "Music"}, root))
	if err != nil {
		t.Fatal(err)
	}
	album := filepath.Join(root, "Music", "Old")
	if err := os.MkdirAll(album, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(name, []byte("song"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(music, "New.flac"))
	for _, name := range []string{"Who？.flac", "cover.jpg", "track.partial"} {
		write(filepath.Join(album, name))
	}

	// The whole album is missing on the computer. Both passes must look inside it.
	inspect := func(keep bool) []string {
		t.Helper()
		p, err := check(ctx, dst, src, root, keep)
		if err != nil {
			t.Fatal(err)
		}
		if p.remove != (count{songs: 1, other: 1}) || p.add.songs != 1 {
			t.Fatalf("unexpected plan: %+v", p)
		}
		if _, err := os.Stat(filepath.Join(root, "Music", "New.flac")); !os.IsNotExist(err) {
			t.Fatal("check copied a song")
		}
		return p.gone
	}
	if len(inspect(false)) != 0 {
		t.Fatal("check kept the removal list")
	}
	gone := inspect(true)
	write(filepath.Join(album, "Later.flac"))
	if n, err := clean(ctx, dst, gone); err != nil || n != 2 {
		t.Fatalf("removed %d files: %v", n, err)
	}
	if left, err := os.ReadDir(album); err != nil || len(left) != 1 || left[0].Name() != "Later.flac" {
		t.Fatalf("left %v: %v", left, err)
	}
}
