package core

import (
	"reflect"
	"testing"
)

type fakeEntry struct{ calls []string }

func (f *fakeEntry) SetTitle(t string) { f.calls = append(f.calls, "title:"+t) }
func (f *fakeEntry) Enable()           { f.calls = append(f.calls, "enable") }
func (f *fakeEntry) Disable()          { f.calls = append(f.calls, "disable") }
func (f *fakeEntry) Show()             { f.calls = append(f.calls, "show") }
func (f *fakeEntry) Hide()             { f.calls = append(f.calls, "hide") }

// A hidden entry must not be touched until it is shown again: on Windows a
// title change re-inserts it and a second Hide fails ("menu item not found").
func TestMenuEntryApplierLeavesHiddenEntriesAlone(t *testing.T) {
	f := &fakeEntry{}
	item := NewTrayItem()
	item.bind(TrayAction{Title: "Upload", Hidden: true}, newMenuEntryApplier(f).apply)
	item.Show("Upload 2 edited files")
	item.SetEnabled(false)
	item.Hide()
	item.Show("Upload 1 edited file")
	item.SetEnabled(true) // a change made while hidden is applied on Show
	item.Hide()
	item.SetEnabled(false)
	item.Show("")

	want := []string{
		"hide",
		"title:Upload 2 edited files", "enable", "show",
		"title:Upload 2 edited files", "disable",
		"hide",
		"title:Upload 1 edited file", "disable", "show",
		"title:Upload 1 edited file", "enable",
		"hide",
		"title:Upload 1 edited file", "disable", "show",
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls:\n got %q\nwant %q", f.calls, want)
	}
}
