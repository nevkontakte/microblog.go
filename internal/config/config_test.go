package config

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/form"
	"github.com/nevkontakte/microblog.go/internal/httperror"
)

// The probes use the environment of the original, with itsdangerous 2.1.2:
//
//	from itsdangerous import URLSafeTimedSerializer as S
//	s = S("s3cret", salt="http://localhost:8000.session")
//
// and a signer whose get_timestamp gives 1700000000, unless a case says otherwise.
const (
	secret      = "s3cret"
	sessionSalt = "http://localhost:8000.session"
	csrfSalt    = "http://localhost:8000.csrf"
	signedAt    = 1700000000
)

func newSerializer(salt string, at int64) *URLSafeTimedSerializer {
	s := NewURLSafeTimedSerializer(secret, salt)
	s.Now = func() time.Time { return time.Unix(at, 0) }
	return s
}

// The tokens that the original makes, and that do not use zlib.
func TestURLSafeTimedSerializerDumps(t *testing.T) {
	tests := []struct {
		name string
		salt string
		at   int64
		obj  any
		want string
	}{
		// s.dumps({"is_logged_in": True})
		{"session true", sessionSalt, signedAt, map[string]any{"is_logged_in": true},
			"eyJpc19sb2dnZWRfaW4iOnRydWV9.ZVPxAA.EjRh1nMcS7htMkXrhU864IAs8AU"},
		// s.dumps({"is_logged_in": False})
		{"session false", sessionSalt, signedAt, map[string]any{"is_logged_in": false},
			"eyJpc19sb2dnZWRfaW4iOmZhbHNlfQ.ZVPxAA.9_U-jaTVB8PD1k5cI7ZwQfnSKJ0"},
		// S("s3cret", salt=csrf_salt).dumps("9f86d081884c7d659a2feaa0c55ad015")
		{"csrf", csrfSalt, signedAt, "9f86d081884c7d659a2feaa0c55ad015",
			"IjlmODZkMDgxODg0YzdkNjU5YTJmZWFhMGM1NWFkMDE1Ig.ZVPxAA.Gok4ZZzM1yPTS2NfZb1apdEZc5A"},
		// S("s3cret", salt=csrf_salt).dumps("a3c1f0e8b2d4967e5f1a0b3c8d2e4f61")
		{"csrf 2", csrfSalt, signedAt, "a3c1f0e8b2d4967e5f1a0b3c8d2e4f61",
			"ImEzYzFmMGU4YjJkNDk2N2U1ZjFhMGIzYzhkMmU0ZjYxIg.ZVPxAA.cbbXGy2URD0SO37OWVmO5UMsHhg"},
		// timestamp 258: int_to_bytes strips the leading zero bytes, so the timestamp is
		// b"\x01\x02" ("AQI").
		{"small timestamp", csrfSalt, 258, "x", "Ingi.AQI.NVRdNywibFNcSFr2CQDipIK4E1U"},
		// timestamp 0: no bytes, so the timestamp part is empty.
		{"zero timestamp", csrfSalt, 0, "x", "Ingi..xF7e_ilFWyVVnVsaegXS9aDmuh4"},
		// s.dumps(5)
		{"number", sessionSalt, signedAt, 5, "NQ.ZVPxAA.BVjDZorwkhSSYcuZ98qm63qI_mE"},
		// s.dumps([1, "b", None, True])
		{"list", sessionSalt, signedAt, []any{1, "b", nil, true},
			"WzEsImIiLG51bGwsdHJ1ZV0.ZVPxAA.lGUbZBsOFsmNw3jhyE7vXGhkoBI"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newSerializer(tt.salt, tt.at).Dumps(tt.obj)
			if err != nil {
				t.Fatalf("want: URLSafeTimedSerializer.Dumps(%v) returns no error; got: %v", tt.obj, err)
			}
			if got != tt.want {
				t.Errorf("want: URLSafeTimedSerializer.Dumps(%v) returns %q; got: %q", tt.obj, tt.want, got)
			}
		})
	}
}

// A payload that zlib makes shorter starts with a dot. The bytes of the compressed
// payload can differ between Go and Python (ADR 0039), so this test reads the token back.
//
//	s.dumps("a" * 100) gives
//	".eJxTSqQDUAIArdsmKQ.ZVPxAA.aOSXYa61WGq_53WBiPTcMrlzJwk"
func TestURLSafeTimedSerializerDumpsCompressed(t *testing.T) {
	s := newSerializer(sessionSalt, signedAt)
	obj := strings.Repeat("a", 100)
	token, err := s.Dumps(obj)
	if err != nil {
		t.Fatalf("want: URLSafeTimedSerializer.Dumps() returns no error; got: %v", err)
	}
	if !strings.HasPrefix(token, ".") {
		t.Errorf("want: URLSafeTimedSerializer.Dumps() returns a token that starts with a dot; got: %q", token)
	}
	got, err := s.Loads(token, 10*time.Second)
	if err != nil {
		t.Fatalf("want: URLSafeTimedSerializer.Loads(%q) returns no error; got: %v", token, err)
	}
	if diff := cmp.Diff(obj, got); diff != "" {
		t.Errorf("URLSafeTimedSerializer.Loads(%q) returned diff (-want,+got):\n%s", token, diff)
	}
}

// The tokens that the original made. They must load, also the ones with zlib.
func TestURLSafeTimedSerializerLoads(t *testing.T) {
	tests := []struct {
		name   string
		salt   string
		token  string
		now    int64
		maxAge time.Duration
		want   any
	}{
		// s.dumps({"is_logged_in": True}); s.loads(token, max_age=10) at the same second
		{"session", sessionSalt, "eyJpc19sb2dnZWRfaW4iOnRydWV9.ZVPxAA.EjRh1nMcS7htMkXrhU864IAs8AU",
			signedAt, 10 * time.Second, map[string]any{"is_logged_in": true}},
		// The same token, loaded when its age is equal to max_age=10. Python accepts it.
		{"age is max_age", sessionSalt, "eyJpc19sb2dnZWRfaW4iOnRydWV9.ZVPxAA.EjRh1nMcS7htMkXrhU864IAs8AU",
			signedAt + 10, 10 * time.Second, map[string]any{"is_logged_in": true}},
		// S("s3cret", salt=csrf_salt).dumps("0123456789abcdef0123456789abcdef"): zlib
		{"csrf with zlib", csrfSalt,
			".eJxTMjA0MjYxNTO3sExMSk5JTUPnKwEAkmIJCQ.ZVPxAA.4ym7qPhWIfEASWSlgc-Y6AxpBdU",
			signedAt, 10 * time.Second, "0123456789abcdef0123456789abcdef"},
		// s.dumps("a" * 100): zlib
		{"string with zlib", sessionSalt, ".eJxTSqQDUAIArdsmKQ.ZVPxAA.aOSXYa61WGq_53WBiPTcMrlzJwk",
			signedAt, 10 * time.Second, strings.Repeat("a", 100)},
		// s.dumps(5): the JSON number is a float64 in Go
		{"number", sessionSalt, "NQ.ZVPxAA.BVjDZorwkhSSYcuZ98qm63qI_mE", signedAt, 10 * time.Second, float64(5)},
		// s.dumps([1, "b", None, True])
		{"list", sessionSalt, "WzEsImIiLG51bGwsdHJ1ZV0.ZVPxAA.lGUbZBsOFsmNw3jhyE7vXGhkoBI",
			signedAt, 10 * time.Second, []any{float64(1), "b", nil, true}},
		// s.dumps("x") at timestamp 258, and at timestamp 0
		{"small timestamp", csrfSalt, "Ingi.AQI.NVRdNywibFNcSFr2CQDipIK4E1U", 258, 10 * time.Second, "x"},
		{"zero timestamp", csrfSalt, "Ingi..xF7e_ilFWyVVnVsaegXS9aDmuh4", 0, 10 * time.Second, "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newSerializer(tt.salt, tt.now).Loads(tt.token, tt.maxAge)
			if err != nil {
				t.Fatalf("want: URLSafeTimedSerializer.Loads(%q) returns no error; got: %v", tt.token, err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("URLSafeTimedSerializer.Loads(%q) returned diff (-want,+got):\n%s", tt.token, diff)
			}
		})
	}
}

// itsdangerous counts the age in whole seconds: 10.5 seconds after the signature is an
// age of 10, so max_age=10 accepts the token.
func TestURLSafeTimedSerializerLoadsWholeSeconds(t *testing.T) {
	const good = "eyJpc19sb2dnZWRfaW4iOnRydWV9.ZVPxAA.EjRh1nMcS7htMkXrhU864IAs8AU"
	s := NewURLSafeTimedSerializer(secret, sessionSalt)
	s.Now = func() time.Time { return time.Unix(signedAt+10, 5e8) }
	if _, err := s.Loads(good, 10*time.Second); err != nil {
		t.Errorf("want: URLSafeTimedSerializer.Loads(%q) at 10.5 seconds returns no error; got: %v", good, err)
	}
}

// Each of these tokens raises an error of the BadData family in the original:
// s.loads(token, max_age=10) with a signer whose get_timestamp gives the time of the case.
func TestURLSafeTimedSerializerLoadsErrors(t *testing.T) {
	const good = "eyJpc19sb2dnZWRfaW4iOnRydWV9.ZVPxAA.EjRh1nMcS7htMkXrhU864IAs8AU"
	tests := []struct {
		name  string
		salt  string
		token string
		now   int64
	}{
		// SignatureExpired: age 11 > 10
		{"expired", sessionSalt, good, signedAt + 11},
		// SignatureExpired: age -1 < 0
		{"from the future", sessionSalt, good, signedAt - 1},
		// BadSignature: No b'.' found in value
		{"no separator", sessionSalt, "nodots", signedAt},
		// BadSignature
		{"empty", sessionSalt, "", signedAt},
		// BadTimeSignature: the signature does not match
		{"bad signature", sessionSalt, good[:len(good)-2] + "AA", signedAt},
		// BadTimeSignature: S("other", salt=salt).loads(token) and S(secret, salt="x").loads(token)
		{"other salt", "x", good, signedAt},
		// S("s3cret", salt=salt).loads("a.b.!", max_age=10): BadTimeSignature
		{"signature not base64", sessionSalt, "a.b.!", signedAt},
		// BadPayload, with a good signature: sign(b"!!!")
		{"payload not base64", sessionSalt, "!!!.ZVPxAA.4zRiBKApvO0qiujGriRFW0hxlB8", signedAt},
		// BadPayload, with a good signature: sign(b"." + b64(b"notzlib"))
		{"payload not zlib", sessionSalt, ".bm90emxpYg.ZVPxAA.ivoBAn8vJ9Nh_Wpt877Of3hzOn4", signedAt},
		// BadPayload, with a good signature: sign(b64(b"{nope"))
		{"payload not JSON", sessionSalt, "e25vcGU.ZVPxAA.ZSOyhH7b40m_tta4l104-qCAJuE", signedAt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newSerializer(tt.salt, tt.now).Loads(tt.token, 10*time.Second)
			if err == nil {
				t.Errorf("want: URLSafeTimedSerializer.Loads(%q) returns an error; got: %v", tt.token, got)
			}
		})
	}

	t.Run("other secret", func(t *testing.T) {
		s := NewURLSafeTimedSerializer("other", sessionSalt)
		s.Now = func() time.Time { return time.Unix(signedAt, 0) }
		if got, err := s.Loads(good, 10*time.Second); err == nil {
			t.Errorf("want: URLSafeTimedSerializer.Loads(%q) with another secret returns an error; got: %v", good, got)
		}
	})
}

// bcrypt uses only the first 72 bytes of a password. The hash is Python's
// bcrypt.hashpw(b"a" * 72, bcrypt.gensalt(4)). Python's bcrypt.checkpw gives True for the
// 73-byte password and False for the other two.
func TestVerifyPassword(t *testing.T) {
	Cfg = &Config{AdminPassword: "$2b$04$plCgfij/NKAg8mZE/9MAiOOLDvaD7VValpqcbnAvK9BUKF6jmagia"}
	tests := []struct {
		pwd  string
		want bool
	}{
		{strings.Repeat("a", 72), true},
		{strings.Repeat("a", 72) + "b", true},
		{strings.Repeat("a", 71) + "b", false},
		{strings.Repeat("a", 71), false},
	}
	for _, tt := range tests {
		got, err := VerifyPassword(tt.pwd)
		if err != nil {
			t.Fatalf("want: config.VerifyPassword(%d bytes, ending in %q) returns no error; got: %v",
				len(tt.pwd), tt.pwd[len(tt.pwd)-1:], err)
		}
		if got != tt.want {
			t.Errorf("want: config.VerifyPassword(%d bytes, ending in %q) returns %v; got: %v",
				len(tt.pwd), tt.pwd[len(tt.pwd)-1:], tt.want, got)
		}
	}
}

// The signature of the media proxy: python's
//
//	hm = hmac.new(b"s3cret", digestmod=hashlib.sha256)
//	hm.update(f"{expires}".encode()); hm.update(b"|"); hm.update(url.encode())
//	base64.urlsafe_b64encode(hm.digest()).decode()
//
// The signature keeps its "=" padding. The second URL has characters that are not ASCII
// and that need quotes.
func TestHMACSHA256(t *testing.T) {
	Cfg = &Config{Secret: secret}
	tests := []struct {
		name    string
		expires string
		url     string
		want    string
	}{
		{"simple", "19675", "https://example.com/a.png", "yFOqAExAczQUqlBhUP7CdzfwMqLE3peIm1hMTBlga8c="},
		{"not ASCII", "19675", "https://example.com/é?a=b&c=d e", "nzmE43ieHC_4RKClDLHzAGm5cJf5zxXmvMyuvSIxVCk="},
		{"empty", "0", "", "4Riq0npGxzJMa0AEu0Do8A-lS2LIReecMUbadzPJoF8="},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hm := HMACSHA256()
			hm.Write([]byte(tt.expires))
			hm.Write([]byte("|"))
			hm.Write([]byte(tt.url))
			got := base64.URLEncoding.EncodeToString(hm.Sum(nil))
			if got != tt.want {
				t.Errorf("want: config.HMACSHA256() signs %q and %q as %q; got: %q", tt.expires, tt.url, tt.want, got)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

// The probes of TestDecodeConfig run in the Python 3.11 environment of the original, with
// pydantic 1.10.10, tomli and a copy of the models of app/config.py:
//
//	Config.parse_obj(tomli.loads(text))
//
// base is the text of the probe "minimal". Each case adds to it or removes from it.
const base = `domain = "example.com"
username = "alice"
admin_password = "hash"
name = "Alice"
summary = "Hi"
https = true
secret = "s3cret"
`

// minimal is the result for base: the required fields and the defaults of the model.
func minimal() *Config {
	return &Config{
		Domain:                "example.com",
		Username:              "alice",
		AdminPassword:         "hash",
		Name:                  "Alice",
		Summary:               "Hi",
		HTTPS:                 true,
		Secret:                "s3cret",
		TrustedHosts:          []string{"127.0.0.1"},
		CodeHighlightingTheme: "friendly_grayscale",
		BlockedServers:        []blockedServer{},
		InboxRetention:        Duration[Days]{15 * 24 * time.Hour},
		SessionTimeout:        Duration[Seconds]{3 * 24 * time.Hour},
		CSRFTokenExp:          Duration[Seconds]{time.Hour},
		DisabledNotifications: []string{},
	}
}

func TestDecodeConfig(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		want    *Config
		wantErr []string // the parts that the error text must have
	}{
		// Config.parse_obj(tomli.loads(base)) gives the defaults of the model:
		// trusted_hosts=['127.0.0.1'], inbox_retention_days=15, session_timeout=259200,
		// csrf_token_exp=3600, privacy_replace=None, metadata=None, blocked_servers=[].
		{name: "minimal", text: base, want: minimal()},
		// base plus every optional field, with a value that is not the default. The probe
		// gives the same values. The second blocked server has reason=None.
		{name: "all optional fields", text: base + `
icon_url = "https://example.com/icon.png"
image_url = "https://example.com/image.png"
debug = true
trusted_hosts = ["10.0.0.1", "10.0.0.2"]
manually_approves_followers = true
code_highlighting_theme = "monokai"
custom_footer = "bye {version}"
emoji = "x y"
also_known_as = "https://other.example/alice"
hides_followers = true
hides_following = true
inbox_retention_days = 30
custom_content_security_policy = "default-src 'self'"
webfinger_domain = "example.org"
sqlalchemy_database = "/tmp/db.sqlite"
key_path = "/tmp/key.pem"
session_timeout = 60
csrf_token_exp = 120
disabled_notifications = ["like", "announce"]
id = "https://example.com/blog"

[[privacy_replace]]
domain = "twitter.com"
replace_by = "nitter.net"

[[metadata]]
key = "Site"
value = "example.com"

[[blocked_servers]]
hostname = "bad.example"
reason = "spam"

[[blocked_servers]]
hostname = "worse.example"
`, want: &Config{
			Domain:                      "example.com",
			Username:                    "alice",
			AdminPassword:               "hash",
			Name:                        "Alice",
			Summary:                     "Hi",
			HTTPS:                       true,
			IconURL:                     ptr("https://example.com/icon.png"),
			ImageURL:                    ptr("https://example.com/image.png"),
			Secret:                      "s3cret",
			Debug:                       true,
			TrustedHosts:                []string{"10.0.0.1", "10.0.0.2"},
			ManuallyApprovesFollowers:   true,
			PrivacyReplace:              []privacyReplace{{Domain: "twitter.com", ReplaceBy: "nitter.net"}},
			Metadata:                    []profileMetadata{{Key: "Site", Value: "example.com"}},
			CodeHighlightingTheme:       "monokai",
			BlockedServers:              []blockedServer{{Hostname: "bad.example", Reason: ptr("spam")}, {Hostname: "worse.example"}},
			CustomFooter:                ptr("bye {version}"),
			Emoji:                       ptr("x y"),
			AlsoKnownAs:                 ptr("https://other.example/alice"),
			HidesFollowers:              true,
			HidesFollowing:              true,
			InboxRetention:              Duration[Days]{30 * 24 * time.Hour},
			CustomContentSecurityPolicy: ptr("default-src 'self'"),
			WebfingerDomain:             ptr("example.org"),
			SQLAlchemyDatabase:          ptr("/tmp/db.sqlite"),
			KeyPath:                     ptr("/tmp/key.pem"),
			SessionTimeout:              Duration[Seconds]{time.Minute},
			CSRFTokenExp:                Duration[Seconds]{2 * time.Minute},
			DisabledNotifications:       []string{"like", "announce"},
			ID:                          ptr("https://example.com/blog"),
		}},
		// base without the line of domain: ValidationError, loc ('domain',), value_error.missing
		{name: "missing required field", text: strings.Replace(base, `domain = "example.com"`+"\n", "", 1),
			wantErr: []string{"domain: field required"}},
		// base without domain and secret: ValidationError with one error for each field
		{name: "two missing required fields",
			text:    strings.Replace(strings.Replace(base, `domain = "example.com"`+"\n", "", 1), `secret = "s3cret"`+"\n", "", 1),
			wantErr: []string{"domain: field required", "secret: field required"}},
		// base plus [[privacy_replace]] with only domain: ValidationError,
		// loc ('privacy_replace', 0, 'replace_by'), value_error.missing
		{name: "missing field in a table", text: base + "[[privacy_replace]]\ndomain = \"a\"\n",
			wantErr: []string{"privacy_replace[0].replace_by: field required"}},
		// base plus inbox_retention_days = "abc": ValidationError, loc
		// ('inbox_retention_days',), type_error.integer. Pydantic also converts some values
		// that the typed decode refuses, for example https = "yes". This case uses a value
		// that both implementations refuse.
		// pydantic accepts an empty text. The port refuses it (ADR 0040).
		{name: "empty required text", text: strings.Replace(base, `name = "Alice"`, `name = ""`, 1),
			wantErr: []string{"name: field required"}},
		{name: "value of the wrong type", text: base + `inbox_retention_days = "abc"` + "\n",
			wantErr: []string{"inbox_retention_days"}},
		// base plus no_such_key = 1: the probe gives the same model as for base.
		{name: "duration that is not an integer", text: base + "session_timeout = 1.5\n",
			wantErr: []string{"session_timeout", "is not an integer"}},
		{name: "duration too large", text: base + "inbox_retention_days = 200000\n",
			wantErr: []string{"inbox_retention_days", "too large"}},
		{name: "unknown key", text: base + "no_such_key = 1\n", want: minimal()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeConfig(tt.text)
			if len(tt.wantErr) > 0 {
				if err == nil {
					t.Fatalf("want: config.decodeConfig() returns an error; got: no error, config %+v", got)
				}
				for _, part := range tt.wantErr {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("want: config.decodeConfig() error has %q; got: %q", part, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("want: config.decodeConfig() returns no error; got: %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("config.decodeConfig() returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}

// setCSRF sets the configuration that the CSRF tokens need.
func setCSRF(t testing.TB) {
	t.Helper()
	oldCfg, oldSerializer := Cfg, CSRFSerializer
	t.Cleanup(func() { Cfg, CSRFSerializer = oldCfg, oldSerializer })
	Cfg = &Config{Secret: secret, CSRFTokenExp: Duration[Seconds]{time.Hour}}
	CSRFSerializer = NewURLSafeTimedSerializer(secret, csrfSalt)
}

// urlEncodedCT is the content type of a URL-encoded form.
const urlEncodedCT = "application/x-www-form-urlencoded"

// callCSRFMiddleware sends a POST of body, of the type contentType, to target through
// CSRFMiddleware. It reports whether the next handler got the request, and the error that
// the middleware gave to writeError.
func callCSRFMiddleware(target, contentType, body string) (passed bool, err error) {
	writeError := func(_ http.ResponseWriter, _ *http.Request, e error) { err = e }
	handler := CSRFMiddleware(writeError)(http.HandlerFunc(
		func(http.ResponseWriter, *http.Request) { passed = true }))
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	handler.ServeHTTP(httptest.NewRecorder(), r)
	return passed, err
}

func TestCSRFMiddlewarePassesAValidToken(t *testing.T) {
	setCSRF(t)
	token, err := GenerateCSRFToken()
	if err != nil {
		t.Fatalf("want: GenerateCSRFToken() returns no error; got: %v", err)
	}

	passed, err := callCSRFMiddleware("/", urlEncodedCT, "csrf_token="+token)

	if err != nil {
		t.Errorf("want: CSRFMiddleware() writes no error; got: %v", err)
	}
	if !passed {
		t.Errorf("want: CSRFMiddleware() calls the next handler; got: no call")
	}
}

func TestCSRFMiddlewareRefuses(t *testing.T) {
	const expired = "The security token has expired, "
	missing := &form.ValidationError{Errors: []form.FieldError{{
		Loc:  []any{"body", "csrf_token"},
		Msg:  "field required",
		Type: "value_error.missing",
	}}}
	tests := []struct {
		name   string
		target string
		// contentType is urlEncodedCT when it is "".
		contentType string
		body        string
		// Exactly one of wantValidation and wantServer is set.
		wantValidation *form.ValidationError
		wantServer     *httperror.ServerError
	}{
		{
			name: "body that does not parse", target: "/",
			// A multipart body without a part.
			contentType: "multipart/form-data; boundary=x", body: "not a part",
			wantServer: &httperror.ServerError{
				Status: http.StatusBadRequest,
				Detail: "There was an error parsing the body",
			},
		},
		{name: "no token", target: "/", body: "a=1", wantValidation: missing},
		{
			name: "token in the query", target: "/?csrf_token=x", body: "a=1",
			wantValidation: missing,
		},
		{
			name: "invalid token", target: "/", body: "csrf_token=bad",
			wantServer: &httperror.ServerError{
				Status: http.StatusForbidden,
				Detail: expired + "please try again",
			},
		},
		{
			name: "invalid token with a redirect URL", target: "/",
			body: "csrf_token=bad&redirect_url=%2Fadmin%2Fnew",
			wantServer: &httperror.ServerError{
				Status: http.StatusForbidden,
				Detail: expired + `<a href="/admin/new">please try again</a>`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setCSRF(t)

			contentType := tt.contentType
			if contentType == "" {
				contentType = urlEncodedCT
			}
			passed, err := callCSRFMiddleware(tt.target, contentType, tt.body)

			if passed {
				t.Errorf("want: CSRFMiddleware() does not call the next handler; got: a call")
			}
			if tt.wantValidation != nil {
				validationErr, ok := errors.AsType[*form.ValidationError](err)
				if !ok {
					t.Fatalf("want: CSRFMiddleware() writes a *form.ValidationError; got: %v", err)
				}
				if diff := cmp.Diff(tt.wantValidation, validationErr); diff != "" {
					t.Errorf("CSRFMiddleware() error returned diff (-want,+got):\n%s", diff)
				}
				return
			}
			serverErr, ok := errors.AsType[*httperror.ServerError](err)
			if !ok {
				t.Fatalf("want: CSRFMiddleware() writes a *httperror.ServerError; got: %v", err)
			}
			if diff := cmp.Diff(tt.wantServer, serverErr); diff != "" {
				t.Errorf("CSRFMiddleware() error returned diff (-want,+got):\n%s", diff)
			}
		})
	}
}
