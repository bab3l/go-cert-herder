package certherder

import (
	"errors"
	"net/http"
	"testing"
)

func TestCheckServer(t *testing.T) {
	for name, test := range map[string]struct {
		status      int
		body        string
		unsupported bool
		fails       bool
	}{
		"0.3":        {200, `{"version":"0.3.0","api_version":"1.0"}`, false, false},
		"later":      {200, `{"version":"dev","api_version":"1.7","more":1}`, false, false},
		"next major": {200, `{"version":"1.0.0","api_version":"2.0"}`, true, true},
		"old":        {404, `404 page not found`, true, true},
		"bad key":    {401, `{"error":{"code":"unauthenticated","message":"no"}}`, false, true},
	} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/version" {
				t.Errorf("asked for %s", r.URL.Path)
			}
			answer(w, test.status, test.body)
		})
		version, err := c.CheckServer(t.Context())
		// A server that answered with a version has it returned, also if unsupported.
		if (version != nil) != (test.status == 200) {
			t.Errorf("%s: version %v", name, version)
		}
		if (err != nil) != test.fails || errors.Is(err, ErrUnsupportedServer) != test.unsupported {
			t.Errorf("%s: %v", name, err)
		}
	}
}
