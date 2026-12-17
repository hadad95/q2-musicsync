package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Q2 Pod takes an action called stop as the app closing, and leaves its page.
func TestStopStaysOnThePage(t *testing.T) {
	checking := &run{phase: "Connecting"}
	copying := &run{copying: true, plan: &plan{add: count{songs: 2}, bytes: 10}}
	for _, r := range []*run{checking, copying} {
		rows := r.rows()
		if last := rows[len(rows)-1]; last.kind != "action" || last.uri != "halt" {
			t.Errorf("the stop row is %+v", last)
		}
	}
	a := &app{run: copying}
	if a.answer("halt", ""); !copying.isStopped() {
		t.Error("halt didn't stop it")
	}
}

// Q2 Pod asks for an open page again and again: only a press may start a sync.
func TestAskingAgainStartsNothing(t *testing.T) {
	a := &app{dir: t.TempDir(), turn: 7, news: [2]string{"Sync finished", "1 added."}}
	if err := os.WriteFile(filepath.Join(a.dir, "settings.ini"), []byte("address = 10.0.0.2\n[webdav]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"7", "6", "", "9"} {
		if a.answer("sync", old); a.run != nil {
			t.Fatalf("asking with %q started a sync", old)
		}
	}
	if _, rows := a.answer("menu", ""); len(rows) != 4 || rows[0].uri != "sync" || rows[0].context != "8" {
		t.Errorf("the first page is %+v", rows)
	}
	a.run = &run{what: "sync", phase: "Connecting"}
	if _, rows := a.answer("menu", ""); len(rows) != 4 || rows[0].context != "" || rows[0].subtitle != "Connecting" {
		t.Errorf("the first page during a sync is %+v", rows)
	}
	a.run, a.asking = nil, &plan{remove: count{songs: 30}}
	_, rows := a.answer("menu", "")
	if a.answer("sync", rows[0].context); a.run != nil || a.asking == nil {
		t.Error("going back to the question started a sync")
	}
}
