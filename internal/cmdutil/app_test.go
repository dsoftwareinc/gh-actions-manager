package cmdutil

import "testing"

func TestRemoteRepoName(t *testing.T) {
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
			name:    "url without scheme",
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
			name:    "missing host after scheme",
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
		{
			name:    "enterprise url with a port",
			input:   "https://github.example.com:8443/acme/app",
			apiHost: "github.example.com:8443",
			want:    "acme/app",
			ok:      true,
		},
		{
			name:    "another port",
			input:   "https://github.example.com:8443/acme/app",
			apiHost: "github.example.com",
			want:    "",
			ok:      false,
		},
		{
			name:    "default port",
			input:   "https://github.example.com:443/acme/app",
			apiHost: "github.example.com",
			want:    "acme/app",
			ok:      true,
		},
		{
			name:    "folders, not a host",
			input:   "src/acme/app",
			apiHost: "github.com",
			want:    "",
			ok:      false,
		},
		{
			name:    "relative path",
			input:   "../acme/app",
			apiHost: "github.com",
			want:    "",
			ok:      false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := RemoteRepoName(tt.input, tt.apiHost)
			if got != tt.want {
				t.Errorf("got: %q, want: %q", got, tt.want)
			}
			if (err == nil) != tt.ok {
				t.Errorf("got err: %v, want ok: %v", err, tt.ok)
			}
		})
	}
}
