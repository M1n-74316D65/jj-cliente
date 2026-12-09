package jj_test

import (
	"reflect"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParseGitRemotes(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []jj.GitRemote
	}{
		{
			name: "empty",
			in:   "\n  \r\n",
			want: nil,
		},
		{
			name: "standard_and_spaces_in_url",
			in:   "mirror /tmp/path with spaces/repo.git\r\norigin https://github.com/org/repo.git\n",
			want: []jj.GitRemote{
				{Name: "mirror", URL: "/tmp/path with spaces/repo.git"},
				{Name: "origin", URL: "https://github.com/org/repo.git"},
			},
		},
		{
			name: "tabs_and_single_token",
			in:   "upstream\tssh://git@example.com/team/app.git\nlocalonly\n",
			want: []jj.GitRemote{
				{Name: "upstream", URL: "ssh://git@example.com/team/app.git"},
				{Name: "localonly", URL: ""},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := jj.ParseGitRemotes([]byte(tc.in))
			if err != nil {
				t.Fatalf("ParseGitRemotes failed: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseGitRemotes = %#v, want %#v", got, tc.want)
			}
		})
	}
}
