package cmdutil

import "testing"

func TestNormalizeRemoteRepoName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
		ok    bool
	}{
		{
			name:  "owner/repo",
			input: "golang/go",
			want:  "golang/go",
			ok:    true,
		},
		{
			name:  "https url",
			input: "https://github.com/golang/go",
			want:  "golang/go",
			ok:    true,
		},
		{
			name:  "http url",
			input: "http://github.com/golang/go",
			want:  "golang/go",
			ok:    true,
		},
		{
			name:  "github url",
			input: "github.com/golang/go",
			want:  "golang/go",
			ok:    true,
		},
		{
			name:  "invalid name",
			input: "golang",
			want:  "",
			ok:    false,
		},
		{
			name:  "invalid host",
			input: "gitlab.com/golang/go",
			want:  "",
			ok:    false,
		},
		{
			name:  "extra path",
			input: "https://github.com/golang/go/extra",
			want:  "",
			ok:    false,
		},
		{
			name:  "trailing slash",
			input: "https://github.com/golang/go/",
			want:  "",
			ok:    false,
		},
	}
	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {
			got, ok := NormalizeRemoteRepoName(tt.input)

			if got != tt.want {
				t.Errorf("got: %q, want: %q", got, tt.want)
			}

			if ok != tt.ok {
				t.Errorf("got ok: %v, want: %v", ok, tt.ok)
			}

		})
	}
}
