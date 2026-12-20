package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"musicsync/settings"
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

// The library is only suggested, and only after a sync that changed something.
func TestLibraryIsSuggested(t *testing.T) {
	for _, removed := range []int64{0, 1} {
		a := &app{dir: t.TempDir()}
		a.finish(&run{what: "sync", plan: &plan{remove: count{songs: int(removed)}}}, "synced", []int64{0, removed})
		if rows := a.status(settings.Settings{}); len(rows) != 1+int(removed) || rows[len(rows)-1].kind != "info" {
			t.Errorf("%d removed: %+v", removed, rows)
		}
	}
}

// Back, then Sync now again, must show the sync under way, not start another beside it.
func TestPressWhileRunningShowsIt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/settings.ini", []byte("ADDRESS = 192.0.2.1\n[webdav]\nUSER = q2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"sync", "check"} {
		under := &run{what: what, phase: "Connecting", ended: make(chan bool)}
		a := &app{dir: dir, turn: 7, run: under}
		_, rows := a.answer("menu", "")
		for _, r := range rows[:2] { // the running one's row opens its page, the other's only says what runs
			message, _ := a.answer(r.uri, r.context)
			if opens := r.kind == "list"; opens != (r.uri == what) || opens == (message == "A "+what+" is running") {
				t.Errorf("during a %s, %+v says %q", what, r, message)
			}
		}
		for _, r := range rows[:2] { // Sync now and Check for changes, pressed, then asked again as Q2 Pod does
			for range 3 {
				a.answer(r.uri, r.context)
			}
			if a.run != under || a.turn != 7 {
				t.Fatalf("%s pressed during a %s started another", r.uri, what)
			}
		}
	}
}

// Q2 Pod 2.0.6 moves the app's folder. The music stays where it is, so the engine gets the card, not the folder above
// the app's, and what's shown names the folder the app is in.
func TestEitherAppFolder(t *testing.T) {
	for _, folder := range []string{".musicsync", ".q2/apps/musicsync"} {
		a := &app{dir: "/mnt/mmc/" + folder}
		want := []string{"sync", "-allow", "3", "-first", "/mnt/mmc/" + folder + "/settings.ini", "/mnt/mmc"}
		if got := a.args(&run{what: "sync", s: settings.Settings{CardFolder: "Music Sync"}}, 3); !slices.Equal(got, want) {
			t.Errorf("the engine is started with %q", got)
		}
		_, bad := settings.Read(a.file("settings.ini"))
		rows := a.settingsPage(settings.Settings{}, bad)
		for _, r := range rows {
			if !strings.Contains(r.subtitle, " "+folder+"/settings.ini on the card") {
				t.Errorf("in %s, the settings page says %q", folder, r.subtitle)
			}
		}
		a.finish(&run{what: "sync"}, "errors", []int64{0, 0, 1})
		if !strings.HasSuffix(a.news[1], " "+folder+"/sync.log.") {
			t.Errorf("in %s, an error says %q", folder, a.news[1])
		}
	}
}
