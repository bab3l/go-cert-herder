package certherder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const testKey = "ch_abc.SECRETSECRETSECRET"

func serve(t *testing.T, h http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	c, err := New(server.URL, testKey, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func answer(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func TestNewSendsKeyAndUserAgent(t *testing.T) {
	var got *http.Request
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		answer(w, 200, `[]`)
	}, WithUserAgent("tool/1.0"))
	if _, _, err := c.ConsumersAPI.ListConsumers(t.Context()).Execute(); err != nil {
		t.Fatal(err)
	}
	if got.Header.Get("X-API-Key") != testKey || got.URL.Path != "/api/v1/consumers" {
		t.Errorf("key %q, path %q", got.Header.Get("X-API-Key"), got.URL.Path)
	}
	if ua := got.Header.Get("User-Agent"); ua != "tool/1.0 go-cert-herder/"+LibraryVersion {
		t.Errorf("User-Agent %q", ua)
	}
}

func TestNewKeepsAPathPrefix(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		answer(w, 200, `[]`)
	}))
	defer server.Close()
	c, err := New(server.URL+"/certs/", testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.ProfilesAPI.ListProfiles(t.Context()).Execute(); err != nil || path != "/certs/api/v1/profiles" {
		t.Errorf("path %q, %v", path, err)
	}
}

func TestNewRefuses(t *testing.T) {
	for _, args := range [][2]string{
		{"", testKey},
		{"certs.example.com", testKey},
		{"ftp://certs.example.com", testKey},
		{"https://user:PASSWORD@certs.example.com", testKey},
		{"https://certs.example.com?x=1", testKey},
		{"https://user:PASSWORD@%zz", testKey},
		{"https://certs.example.com", ""},
		{"https://certs.example.com", "a\nb"},
	} {
		if _, err := New(args[0], args[1]); err == nil {
			t.Errorf("New(%q, %q) succeeded", args[0], args[1])
		} else if strings.Contains(err.Error(), "PASSWORD") {
			t.Errorf("the error repeats the password: %v", err)
		}
	}
}

func TestKeyStaysOnItsHost(t *testing.T) {
	var leaked string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("X-API-Key")
		answer(w, 200, `[]`)
	}))
	defer other.Close()
	redirect := func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect) //nolint:gosec // a test server
	}

	// Redirects are not followed.
	c := serve(t, redirect)
	_, _, err := c.ConsumersAPI.ListConsumers(t.Context()).Execute()
	if StatusCode(err) != http.StatusTemporaryRedirect {
		t.Errorf("got %v", err)
	}
	// Also a caller who follows them does not send the key elsewhere.
	c = serve(t, redirect, WithHTTPClient(&http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return nil },
	}))
	if _, _, err := c.ConsumersAPI.ListConsumers(t.Context()).Execute(); err != nil || leaked != "" {
		t.Errorf("leaked %q, %v", leaked, err)
	}
}

func TestDebugOutputHasNoSecrets(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "PASSPHRASE") {
			t.Error("the body was not sent")
		}
		w.Header().Set("Set-Cookie", "session=COOKIE")
		answer(w, 201, `{"id":"1","name":"a","role":"admin","key":"ch_new.NEWSECRET"}`)
	}, WithDebug(true))
	c.GetConfig().AddDefaultHeader("Authorization", "Bearer "+testKey)

	created, _, err := c.CredentialsAPI.CreateCredential(t.Context()).
		CredentialInput(*NewCredentialInput("PASSPHRASE", ROLE_ADMIN, time.Now())).Execute()
	if err != nil || created.GetKey() != "ch_new.NEWSECRET" {
		t.Fatal(created, err)
	}
	out := logged.String()
	if !strings.Contains(out, "POST") || !strings.Contains(out, "[REDACTED]") {
		t.Errorf("no debug output: %s", out)
	}
	for _, secret := range []string{"SECRET", "PASSPHRASE", "COOKIE"} {
		if strings.Contains(out, secret) {
			t.Errorf("debug output has %s: %s", secret, out)
		}
	}
}

func TestPrintingHidesSecrets(t *testing.T) {
	c, err := New("https://certs.example.com", testKey)
	if err != nil {
		t.Fatal(err)
	}
	c.GetConfig().AddDefaultHeader("X-API-Key", testKey)
	file := FileInputFromBytes("key.pem", []byte("SECRET KEY"))
	values := []any{
		c, *c, c.APIClient, c.GetConfig(), *c.GetConfig(), c.GetConfig().HTTPClient, c.GetConfig().HTTPClient.Transport,
		&CredentialCreated{Key: PtrString(testKey)}, CredentialCreated{Key: PtrString(testKey)},
		&CredentialInput{Secret: PtrString("SECRET")}, &VersionInput{PrivateKeyPem: PtrString("SECRET")},
		IssuerSecrets{Token: *NewNullableString(PtrString("SECRET"))},
		file, ImportInput{Files: []FileInput{file}, Passwords: []string{"SECRET"}},
		&VersionInput{Passwords: []string{"SECRET"}},
		RootKeyExportInput{Password: "SECRET"}, &PFXInput{Password: "SECRET"},
	}
	for _, v := range values {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
			out := fmt.Sprintf(verb, v)
			if strings.Contains(out, "SECRET") || strings.Contains(out, file.Content) {
				t.Errorf("%s of %T shows a secret: %s", verb, v, out)
			}
		}
	}
}

func TestErrors(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			answer(w, 404, `{"error":{"code":"not_found","message":"no such consumer"}}`)
		case http.MethodDelete:
			answer(w, 409, `{"error":{"code":"in_use","message":"still used"}}`)
		default:
			// Not in the document, and not JSON.
			w.WriteHeader(418)
			_, _ = io.WriteString(w, "<html>")
		}
	})

	_, _, err := c.ConsumersAPI.GetConsumer(t.Context(), "x").Execute()
	if !IsNotFound(err) || IsConflict(err) || ErrorCode(err) != APIERRORCODE_NOT_FOUND {
		t.Errorf("get: %v", err)
	}
	if err.Error() != "404 Not Found not_found: no such consumer" {
		t.Errorf("text %q", err)
	}
	_, err = c.ConsumersAPI.DeleteConsumer(t.Context(), "x").Execute()
	if wrapped := fmt.Errorf("delete: %w", err); !IsConflict(wrapped) || ErrorCode(wrapped) != "in_use" {
		t.Errorf("delete: %v", wrapped)
	}
	_, _, err = c.ConsumersAPI.PatchConsumer(t.Context(), "x").ConsumerPatch(ConsumerPatch{}).Execute()
	if StatusCode(err) != 418 || ErrorCode(err) != "" {
		t.Errorf("patch: %d %v", StatusCode(err), err)
	}
	if other := errors.New("other"); StatusCode(other) != 0 || ErrorCode(other) != "" || IsNotFound(nil) {
		t.Error("an error from elsewhere has a status")
	}
}

func TestErrorWithUnreadableBodyKeepsItsStatus(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(500)
		_, _ = io.WriteString(w, "<html>")
	}, WithRetries(0))
	_, _, err := c.ConsumersAPI.GetConsumer(t.Context(), "x").Execute()
	if StatusCode(err) != 500 || !strings.HasPrefix(err.Error(), "500 ") {
		t.Errorf("got %v", err)
	}
}

func TestDecodingIsTolerant(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, 200, `{"id":"j","kind":"cert.launch","state":"paused","surprise":{"a":1}}`)
	})
	job, _, err := c.JobsAPI.GetJob(t.Context(), "j").Execute()
	if err != nil {
		t.Fatal(err)
	}
	if job.Kind != "cert.launch" || job.State != "paused" || job.State.IsValid() {
		t.Errorf("got %+v", job)
	}
	if job.AdditionalProperties["surprise"] == nil {
		t.Error("the new field is lost")
	}
}

// A PATCH tells apart what is not sent, null and an empty list.
func TestPatchBodies(t *testing.T) {
	unchanged := CertificatePatch{}

	cleared := CertificatePatch{DestinationIds: []string{}, Metadata: &map[string]string{}}
	cleared.SetConsumerIdNil()
	cleared.SetSunsetAtNil()
	cleared.SetRenewalLeadSecondsNil()

	set := CertificatePatch{}
	set.SetProfileId("p")
	set.SetRenewalLeadSeconds(1 << 40)
	set.SetSunsetAt(time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC))
	set.SetRenewalEnabled(false)

	issuer := IssuerPatch{Secrets: &IssuerSecrets{}}
	issuer.Secrets.SetTokenNil()

	zone := DNSZonePatch{}
	zone.SetRegion("")

	for _, test := range []struct {
		body any
		want string
	}{
		{unchanged, `{}`},
		{cleared, `{"consumer_id":null,"destination_ids":[],"metadata":{},"renewal_lead_seconds":null,"sunset_at":null}`},
		{set, `{"profile_id":"p","renewal_enabled":false,"renewal_lead_seconds":1099511627776,"sunset_at":"2027-01-02T03:04:05Z"}`},
		{issuer, `{"secrets":{"token":null}}`},
		{zone, `{"region":""}`},
		{ProfilePatch{}, `{}`},
		{ConsumerPatch{ProfileIds: []string{}}, `{"profile_ids":[]}`},
	} {
		got, err := json.Marshal(test.body)
		if err != nil || string(got) != test.want {
			t.Errorf("got %s, want %s (%v)", got, test.want, err)
		}
	}
}

// New inputs have no defaults of their own: the server applies them.
func TestInputsSendNoDefaults(t *testing.T) {
	for want, body := range map[string]any{
		`{"method":"generate"}`: NewAuthorityInput(AUTHORITYMETHOD_GENERATE),
		`{"files":[]}`:          NewImportInput([]FileInput{}),
		`{}`:                    NewVersionInput(),
	} {
		got, err := json.Marshal(body)
		if err != nil || string(got) != want {
			t.Errorf("got %s, want %s (%v)", got, want, err)
		}
	}
}

func TestIssuerConfig(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, 200, `{"id":"i","name":"v","type":"vault_pki","config":{"address":"https://vault","role":"r",
			"auth":{"method":"token"},"later":true}}`)
	})
	issuer, _, err := c.IssuersAPI.GetIssuer(t.Context(), "i").Execute()
	if err != nil {
		t.Fatal(err)
	}
	config := issuer.Config
	if issuer.Type != ISSUERTYPE_VAULT_PKI || config.GetRole() != "r" || config.Auth.GetMethod() != VAULTAUTHMETHOD_TOKEN ||
		config.AdditionalProperties["later"] != true || config.DirectoryUrl != nil {
		t.Errorf("got %+v", config)
	}
}

func TestCertificateDetail(t *testing.T) {
	var d CertificateDetail
	if err := json.Unmarshal([]byte(`{"id":"c","name":"n","consumer_id":"x","revision":3,"later":1,
		"latest_version":{"id":"v"}}`), &d); err != nil {
		t.Fatal(err)
	}
	c, err := d.Certificate()
	if err != nil {
		t.Fatal(err)
	}
	if c.Id != "c" || c.GetConsumerId() != "x" || c.Revision != 3 || len(c.AdditionalProperties) != 1 {
		t.Errorf("got %+v", c)
	}
}

// The key of a root CA must not go to a temporary file.
func TestBinaryBodiesAreStrings(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-pkcs12")
		_, _ = w.Write([]byte{0, 1, 0xff})
	})
	got, _, err := c.BuiltInCAAPI.ExportAuthorityRootKey(t.Context(), "i", "a").
		RootKeyExportInput(*NewRootKeyExportInput("a long password")).Execute()
	if err != nil || got != "\x00\x01\xff" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestNotFoundOnlyFromCertHerder(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "<html>404 page not found</html>")
	})
	_, _, err := c.ConsumersAPI.GetConsumer(t.Context(), "id").Execute()
	if StatusCode(err) != http.StatusNotFound || IsNotFound(err) {
		t.Errorf("a proxy's 404: status %d, not found %v", StatusCode(err), IsNotFound(err))
	}
	if _, err := c.CheckServer(t.Context()); !errors.Is(err, ErrUnsupportedServer) {
		t.Errorf("CheckServer: %v", err)
	}
}
