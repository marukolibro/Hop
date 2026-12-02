package handler

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"hop/internal/service"
	"hop/locales"
)

// longFailure is the core's log as a rejected config leaves it: a page of
// level=info lines and the error line that says why.
func longFailure() string {
	var log strings.Builder
	for i := range 200 {
		fmt.Fprintf(&log, "time=2025-01-01T00:00:00Z level=info msg=\"loading provider %d\"\n", i)
	}
	log.WriteString("time=2025-01-01T00:00:00Z level=error msg=\"parse config: proxy 0: invalid port\"")
	return log.String()
}

// editorOnWindow builds the add dialog with a URL typed in and a failure of the
// core's own log size, on a window of the given size.
func editorOnWindow(width, height int, failure string) *ui.Tester {
	d := &Dashboard{settings: settingsState{settings: service.DefaultSettings()}}
	d.openEditorDialog(editorAdd, "")
	d.subscription.editor.url = "https://provider.example.com/sub"
	d.subscription.editor.err = failure
	screen := ui.NewTester(func(c *ui.Context) { d.editorDialog(c, c.Theme()) }, width, height)
	screen.Advance(time.Second)
	return screen
}

// TestEditorDialogKeepsItsButtonsInView holds the dialog to the window: the
// log the core returns can run to pages, and the dialog has to scroll it
// instead of pushing its own title, close button and buttons out of sight.
func TestEditorDialogKeepsItsButtonsInView(t *testing.T) {
	// A window barely tall enough for the buttons, one of the usual size, and one
	// with room to spare; the narrow one checks the panel against a short width
	// as well.
	for _, window := range []struct{ width, height int }{{760, 380}, {900, 520}, {900, 900}} {
		screen := editorOnWindow(window.width, window.height, longFailure())
		for _, label := range []string{locales.SubAdd(), locales.Close(), locales.Cancel(), locales.SubAddAndUse()} {
			rect, ok := screen.Find(label)
			if !ok {
				t.Fatalf("%dx%d: %q is missing from the dialog", window.width, window.height, label)
			}
			if rect.W <= 0 || rect.H <= 0 {
				t.Fatalf("%dx%d: %q is not shown (%.0fx%.0f)", window.width, window.height, label, rect.W, rect.H)
			}
			if rect.Y < 0 || rect.Y+rect.H > float32(window.height) {
				t.Errorf("%dx%d: %q sits at %.0f..%.0f, outside the window", window.width, window.height, label, rect.Y, rect.Y+rect.H)
			}
		}
		field, ok := screen.Find(locales.SubFieldAddress())
		if !ok || field.H <= 0 {
			t.Errorf("%dx%d: the form's address field is not shown (%.0fx%.0f)", window.width, window.height, field.W, field.H)
		}
	}
}

// TestEditorDialogScrollsItsForm checks the middle of the dialog is what moves:
// a long failure and a long form scroll there while the button row stays.
func TestEditorDialogScrollsItsForm(t *testing.T) {
	screen := editorOnWindow(900, 520, longFailure())
	before, ok := screen.Find(locales.SubFieldAddress())
	if !ok || before.H <= 0 {
		t.Fatalf("the form's address field is not shown (%.0fx%.0f)", before.W, before.H)
	}
	button, ok := screen.Find(locales.Cancel())
	if !ok {
		t.Fatal("the cancel button is missing from the dialog")
	}
	// A wheel notch down over the form: the question is whether the form is what
	// moves, and the button row is what stays.
	screen.Move(before.X+before.W/2, before.Y+before.H/2)
	screen.Scroll(before.X+before.W/2, before.Y+before.H/2, 0, 60)
	screen.Advance(200 * time.Millisecond)
	after, ok := screen.Find(locales.SubFieldAddress())
	if !ok {
		t.Fatal("the form's address field left the dialog")
	}
	if after.Y >= before.Y {
		t.Errorf("scrolling the form left the address field at %.0f, want it above %.0f", after.Y, before.Y)
	}
	if moved, ok := screen.Find(locales.Cancel()); !ok || moved.Y != button.Y {
		t.Errorf("scrolling the form moved the cancel button from %.0f to %.0f", button.Y, moved.Y)
	}
}
