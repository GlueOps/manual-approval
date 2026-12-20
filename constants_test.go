package main

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestReadWordsDropsEmptyEntries(t *testing.T) {
	t.Setenv(envVarAdditionalApprovedWords, " shipit, ,lgtm2,")
	if got := readWords(envVarAdditionalApprovedWords); !slices.Equal(got, []string{"shipit", "lgtm2"}) {
		t.Fatalf("got %q", got)
	}
}

func TestCheckWords(t *testing.T) {
	builtinApproved, builtinDenied := slices.Clone(approvedWords), slices.Clone(deniedWords)
	testCases := []struct {
		name             string
		approved, denied []string
		wantErr          string
	}{
		{name: "custom words", approved: []string{"shipit", "+1"}, denied: []string{"nope"}},
		{name: "only punctuation", approved: []string{".!"}, wantErr: "only punctuation"},
		{name: "line break", denied: []string{"stop\nnow"}, wantErr: "line break"},
		{name: "case clash with a built-in deny word", approved: []string{"No"}, wantErr: `"No" is an approve word and "no" is a deny word`},
		{name: "clash ignoring trailing punctuation", denied: []string{"approve!"}, wantErr: `"approve" is an approve word and "approve!" is a deny word`},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkWords(append(slices.Clone(builtinApproved), tc.approved...), append(slices.Clone(builtinDenied), tc.denied...))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got error %v, want one containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestWordsMatchLiterally(t *testing.T) {
	old := approvedWords
	approvedWords = []string{".*", "+1"}
	t.Cleanup(func() { approvedWords = old })

	for body, want := range map[string]bool{".*": true, "+1": true, "anything": false, ".": false} {
		got, err := isApproved(body)
		if err != nil || got != want {
			t.Errorf("isApproved(%q) = %t, %v; want %t", body, got, err, want)
		}
	}
}

// A trailing comma used to add an empty word, whose pattern matched a bare ".".
func TestTrailingCommaWordDoesNotApproveDot(t *testing.T) {
	t.Setenv(envVarAdditionalApprovedWords, "shipit,")
	old := approvedWords
	approvedWords = append(slices.Clone(approvedWords), readWords(envVarAdditionalApprovedWords)...)
	t.Cleanup(func() { approvedWords = old })

	if got, _ := isApproved("."); got {
		t.Fatal(`"." approved`)
	}
}

func TestRunRejectsConflictingWordsBeforeCreatingIssue(t *testing.T) {
	old := approvedWords
	t.Cleanup(func() { approvedWords = old })

	f := runWithFake(t, map[string]string{envVarAdditionalApprovedWords: "No"})
	if got := f.writes(); len(got) != 0 {
		t.Fatalf("got writes %v, want none", got)
	}
}

func TestPrintErrorEscapes(t *testing.T) {
	out := captureStdout(t, func() { printError(errors.New("100% bad\r\n::add-mask::x")) })
	want := "::error::100%25 bad%0D\n::error::::add-mask::x\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	f()
	os.Stdout = old
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
