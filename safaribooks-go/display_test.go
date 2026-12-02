package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleIntroOnlyOnce(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	var out bytes.Buffer
	c := newConsole(&out, &out)

	c.Intro()
	first := out.String()
	c.Intro()

	if out.String() != first {
		t.Fatal("Intro printed more than once")
	}
	if got := strings.Count(first, "~"); got != 40 {
		t.Fatalf("separator width = %d, want 40", got)
	}
}

func TestConsoleNonInteractiveProgressDoesNotSpam(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	var out bytes.Buffer
	c := newConsole(&out, &out)

	slot := c.AddBook("Book 1/1: ", "123")
	slot.StartPhase("chapters", 20)
	for i := 1; i <= 20; i++ {
		slot.SetProgress(i, 20)
	}
	slot.StartPhase("styles", 3)
	for i := 1; i <= 3; i++ {
		slot.SetProgress(i, 3)
	}
	slot.Finish(true)

	got := out.String()
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("non-interactive output contains ANSI escapes: %q", got)
	}
	if n := strings.Count(got, "Book 1/1: 123"); n != 3 {
		t.Fatalf("progress printed %d lines, want 3 (two phases + finish):\n%s", n, got)
	}
	if !strings.Contains(got, "chapters 0/20") || !strings.Contains(got, "done") {
		t.Fatalf("unexpected progress output:\n%s", got)
	}
}

func TestConsoleInteractiveRedrawsAllBooks(t *testing.T) {
	var out bytes.Buffer
	c := &Console{
		out:         &out,
		errOut:      &out,
		columns:     80,
		interactive: true,
	}

	c.Intro()
	first := c.AddBook("Book 1/2: ", "111")
	second := c.AddBook("Book 2/2: ", "222")

	first.StartPhase("chapters", 2)
	first.SetProgress(1, 2)
	first.Finish(true)
	second.StartPhase("chapters", 2)
	second.SetProgress(1, 2)
	second.Finish(true)
	c.Finish()

	got := out.String()
	if !strings.Contains(got, "\x1b[") {
		t.Fatalf("interactive output has no cursor movement:\n%q", got)
	}
	if !strings.Contains(got, "Book 1/2: 111") || !strings.Contains(got, "Book 2/2: 222") {
		t.Fatalf("missing book labels:\n%s", got)
	}
	if got := strings.Count(got, "~"); got != 40 {
		t.Fatalf("intro printed %d separator characters, want 40", got)
	}
	if !strings.Contains(got, "100%") {
		t.Fatalf("finished bars are not at 100%%:\n%s", got)
	}
}

func TestDoneMessageIsConcise(t *testing.T) {
	var out bytes.Buffer
	d, err := newDisplay(filepath.Join(t.TempDir(), "info_test.log"), &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)

	d.Done("Books/Test (123)/123.epub")
	got := out.String()
	if !strings.Contains(got, "Done: Books/Test (123)/123.epub") {
		t.Fatalf("missing Done line:\n%s", got)
	}
	for _, unwanted := range []string{"GitHub", "Bye", "renew your Safari Books"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("Done output still contains %q:\n%s", unwanted, got)
		}
	}
}
