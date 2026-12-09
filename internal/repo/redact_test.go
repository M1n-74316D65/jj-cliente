package repo_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

func TestRedact_URLsRegisteredSecretsAndCommandLog(t *testing.T) {
	urlIn := "push https://alice:s3cr3t-tok@github.com/org/repo.git and ssh://git:pw@host.local/r.git and http://u:p@127.0.0.1:8080/repo.git"
	urlGot := repo.RedactString(urlIn)
	wantURL := "push https://***@github.com/org/repo.git and ssh://***@host.local/r.git and http://***@127.0.0.1:8080/repo.git"
	if urlGot != wantURL {
		t.Fatalf("RedactString URL =\n got: %q\nwant: %q", urlGot, wantURL)
	}

	r := repo.NewRedactor()
	r.Register("y")
	r.Register("n")
	r.Register("yes")
	r.Register("no")
	r.Register("shortpass")
	r.Register("shortpass-longer-token")

	if got := r.Redact("yes no y n stayed intact; pass=shortpass-longer-token and shortpass"); got != "yes no y n stayed intact; pass=*** and ***" {
		t.Fatalf("Redact longest-first/ignore-short = %q", got)
	}

	log := repo.NewCommandLog(10)
	log.RegisterSecret("my-super-secret-42")
	log.Add(repo.CommandEntry{
		Command: "jj git push --remote https://bob:pw123@example.com/a.git my-super-secret-42",
		Args:    []string{"git", "push", "https://bob:pw123@example.com/a.git", "token=my-super-secret-42"},
		Stderr:  "auth failed using my-super-secret-42 at https://bob:pw123@example.com/a.git",
	})

	entries := log.Entries()
	if len(entries) != 1 {
		t.Fatalf("entries len = %d, want 1", len(entries))
	}
	e := entries[0]
	for _, needle := range []string{"my-super-secret-42", "bob:pw123"} {
		if strings.Contains(e.Command, needle) || strings.Contains(e.Stderr, needle) {
			t.Fatalf("CommandLog retained plaintext secret %q in entry %+v", needle, e)
		}
		for _, a := range e.Args {
			if strings.Contains(a, needle) {
				t.Fatalf("CommandLog retained plaintext secret %q in Args: %v", needle, e.Args)
			}
		}
	}
	wantArgs := []string{"git", "push", "https://***@example.com/a.git", "token=***"}
	if !reflect.DeepEqual(e.Args, wantArgs) {
		t.Fatalf("redacted Args = %#v, want %#v", e.Args, wantArgs)
	}
}
