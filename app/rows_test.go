package main

import "testing"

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
	if said, _ := a.answer("halt", ""); said != "Stopping" || !copying.isStopped() {
		t.Errorf("halt said %q, stopped %v", said, copying.isStopped())
	}
}
