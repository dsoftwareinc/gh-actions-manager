package cmdutil

import "testing"

func TestNormalizeRemoteRepoName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		apiHost string
		want    string
		ok      bool
	}{
		{
			name:    "owner/repo",
			input:   "golang/go",
			apiHost: "github.com",
			want:    "golang/go",
			ok:      true,
		},
		{
			name:    "https url",
			input:   "https://github.com/golang/go",
			apiHost: "github.com",
			want:    "golang/go",
			ok:      true,
		},
		{
			name:    "http url",
			input:   "http://github.com/golang/go",
			apiHost: "github.com",
			want:    "golang/go",
			ok:      true,
		},
		{
			name:    "url without schema",
			input:   "github.com/golang/go",
			apiHost: "github.com",
			want:    "golang/go",
			ok:      true,
		},
		{
			name:    "enterprise url",
			input:   "https://github.example.com/acme/app",
			apiHost: "github.example.com",
			want:    "acme/app",
			ok:      true,
		},
		{
			name:    "invalid name",
			input:   "golang",
			apiHost: "github.com",
			want:    "",
			ok:      false,
		},
		{
			name:    "wrong host",
			input:   "https://github.com/golang/go",
			apiHost: "github.example.com",
			want:    "",
			ok:      false,
		},
		{
			name:    "missing host after schema",
			input:   "https://golang/go",
			apiHost: "github.com",
			want:    "",
			ok:      false,
		},
		{
			name:    "extra path",
			input:   "https://github.com/golang/go/extra",
			apiHost: "github.com",
			want:    "",
			ok:      false,
		},
		{
			name:    "trailing slash",
			input:   "https://github.com/golang/go/",
			apiHost: "github.com",
			want:    "golang/go",
			ok:      true,
		},
		{
			name:    "git suffix in the end",
			input:   "https://github.com/golang/go.git",
			apiHost: "github.com",
			want:    "golang/go",
			ok:      true,
		},
		{
			name:    "uppercase host",
			input:   "https://GITHUB.COM/golang/go",
			apiHost: "github.com",
			want:    "golang/go",
			ok:      true,
		},
		{
			name:    "www github host",
			input:   "https://www.github.com/golang/go",
			apiHost: "github.com",
			want:    "golang/go",
			ok:      true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NormalizeRemoteRepoName(tt.input, tt.apiHost)

			if got != tt.want {
				t.Errorf("got: %q, want: %q", got, tt.want)
			}

			if ok != tt.ok {
				t.Errorf("got ok: %v, want: %v", ok, tt.ok)
			}
		})
	}
}
