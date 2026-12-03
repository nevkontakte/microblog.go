package config_test

import (
	"encoding/base64"
	"fmt"
	"maps"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/config"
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

func newSerializer(salt string, at int64) *config.URLSafeTimedSerializer {
	s := config.NewURLSafeTimedSerializer(secret, salt)
	s.Now = func() time.Time { return time.Unix(at, 0) }
	return s
}

// The tokens that the original makes, and that do not use zlib. A payload with U+2028 or
// U+2029 is the case where Go's encoding/json differs from Python's json.dumps: Go
// escapes these two characters, and itsdangerous writes them as they are.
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
		// s.dumps({"name": "é😀\x7f<>&\"\\\n\u2028"})
		{"not ASCII", sessionSalt, signedAt, map[string]any{"name": "é😀\x7f<>&\"\\\n\u2028"},
			"eyJuYW1lIjoiw6nwn5iAfzw-JlwiXFxcbuKAqCJ9.ZVPxAA.-m10m5g_D88OqtEXTYrUKzGuNwg"},
		// s.dumps({"name": "\u2029"})
		{"U+2029", sessionSalt, signedAt, map[string]any{"name": "\u2029"},
			"eyJuYW1lIjoi4oCpIn0.ZVPxAA.pb37lgYAOSlfM9lh3vwoRNcpXQI"},
		// s.dumps({"name": "\\u2028"}): a backslash and the text u2028, not U+2028
		{"text u2028", sessionSalt, signedAt, map[string]any{"name": `\u2028`},
			"eyJuYW1lIjoiXFx1MjAyOCJ9.ZVPxAA.j5n1jLnWk6Ejp6spBS41BSxhKCs"},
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
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("Dumps() = %q, want %q", got, tt.want)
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
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, ".") {
		t.Errorf("Dumps() = %q, want a token that starts with a dot", token)
	}
	got, err := s.Loads(token, 10)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(obj, got); diff != "" {
		t.Errorf("Loads(Dumps()) mismatch (-want +got):\n%s", diff)
	}
}

// The tokens that the original made. They must load, also the ones with zlib.
func TestURLSafeTimedSerializerLoads(t *testing.T) {
	tests := []struct {
		name   string
		salt   string
		token  string
		now    int64
		maxAge int
		want   any
	}{
		// s.dumps({"is_logged_in": True}); s.loads(token, max_age=10) at the same second
		{"session", sessionSalt, "eyJpc19sb2dnZWRfaW4iOnRydWV9.ZVPxAA.EjRh1nMcS7htMkXrhU864IAs8AU",
			signedAt, 10, map[string]any{"is_logged_in": true}},
		// The same token, loaded when its age is equal to max_age=10. Python accepts it.
		{"age is max_age", sessionSalt, "eyJpc19sb2dnZWRfaW4iOnRydWV9.ZVPxAA.EjRh1nMcS7htMkXrhU864IAs8AU",
			signedAt + 10, 10, map[string]any{"is_logged_in": true}},
		// S("s3cret", salt=csrf_salt).dumps("0123456789abcdef0123456789abcdef"): zlib
		{"csrf with zlib", csrfSalt,
			".eJxTMjA0MjYxNTO3sExMSk5JTUPnKwEAkmIJCQ.ZVPxAA.4ym7qPhWIfEASWSlgc-Y6AxpBdU",
			signedAt, 10, "0123456789abcdef0123456789abcdef"},
		// s.dumps("a" * 100): zlib
		{"string with zlib", sessionSalt, ".eJxTSqQDUAIArdsmKQ.ZVPxAA.aOSXYa61WGq_53WBiPTcMrlzJwk",
			signedAt, 10, strings.Repeat("a", 100)},
		// s.dumps({"name": "é😀\x7f<>&\"\\\n\u2028"})
		{"not ASCII", sessionSalt, "eyJuYW1lIjoiw6nwn5iAfzw-JlwiXFxcbuKAqCJ9.ZVPxAA.-m10m5g_D88OqtEXTYrUKzGuNwg",
			signedAt, 10, map[string]any{"name": "é😀\x7f<>&\"\\\n\u2028"}},
		// s.dumps(5): the JSON number is a float64 in Go
		{"number", sessionSalt, "NQ.ZVPxAA.BVjDZorwkhSSYcuZ98qm63qI_mE", signedAt, 10, float64(5)},
		// s.dumps([1, "b", None, True])
		{"list", sessionSalt, "WzEsImIiLG51bGwsdHJ1ZV0.ZVPxAA.lGUbZBsOFsmNw3jhyE7vXGhkoBI",
			signedAt, 10, []any{float64(1), "b", nil, true}},
		// s.dumps("x") at timestamp 258, and at timestamp 0
		{"small timestamp", csrfSalt, "Ingi.AQI.NVRdNywibFNcSFr2CQDipIK4E1U", 258, 10, "x"},
		{"zero timestamp", csrfSalt, "Ingi..xF7e_ilFWyVVnVsaegXS9aDmuh4", 0, 10, "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newSerializer(tt.salt, tt.now).Loads(tt.token, tt.maxAge)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Loads() mismatch (-want +got):\n%s", diff)
			}
		})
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
			got, err := newSerializer(tt.salt, tt.now).Loads(tt.token, 10)
			if err == nil {
				t.Errorf("Loads() = %v, want an error", got)
			}
		})
	}

	t.Run("other secret", func(t *testing.T) {
		s := config.NewURLSafeTimedSerializer("other", sessionSalt)
		s.Now = func() time.Time { return time.Unix(signedAt, 0) }
		if got, err := s.Loads(good, 10); err == nil {
			t.Errorf("Loads() = %v, want an error", got)
		}
	})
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
	config.Cfg = &config.Config{Secret: secret}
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
			hm := config.HMACSHA256()
			hm.Write([]byte(tt.expires))
			hm.Write([]byte("|"))
			hm.Write([]byte(tt.url))
			got := base64.URLEncoding.EncodeToString(hm.Sum(nil))
			if got != tt.want {
				t.Errorf("signature = %q, want %q", got, tt.want)
			}
		})
	}
}

// summary has the fields of Config that TestParseConfig compares. Tables has the lists of
// tables, whose element types are not exported.
type summary struct {
	Domain, Username, Name, Summary, AdminPassword string
	HTTPS, Debug                                   bool
	InboxRetentionDays, SessionTimeout             int
	TrustedHosts                                   []string
	Tables                                         string
}

func summarize(c *config.Config) summary {
	tables := fmt.Sprintf("%+v %+v", c.PrivacyReplace, c.Metadata)
	for _, s := range c.BlockedServers {
		reason := "<nil>"
		if s.Reason != nil {
			reason = *s.Reason
		}
		tables += fmt.Sprintf(" %s:%s", s.Hostname, reason)
	}
	return summary{c.Domain, c.Username, c.Name, c.Summary, c.AdminPassword, c.HTTPS, c.Debug,
		c.InboxRetentionDays, c.SessionTimeout, c.TrustedHosts, tables}
}

// TestParseConfig compares ParseConfig with pydantic 1.10.10 and the model Config of the
// original. Each case is the probe in the comment, run in the Python 3.11 environment of
// the original with:
//
//	base = dict(domain="d", username="u", admin_password="x", name="n", summary="s",
//	            https=True, secret="k")
//	Config.parse_obj({**base, **extra})
//
// The values of TOML are int64, float64, bool and string, as BurntSushi/toml decodes them.
func TestParseConfig(t *testing.T) {
	tests := []struct {
		name    string
		extra   map[string]any
		want    func(*summary) // the changes to the summary of the base
		wantErr string         // a part of the error, when the probe raises ValidationError
	}{
		// extra = {}
		{name: "defaults", want: func(*summary) {}},
		// extra = dict(domain=1e16, username=0.5, name=float("nan"), summary=1e-5)
		{name: "float to str", extra: map[string]any{"domain": 1e16, "username": 0.5, "name": math.NaN(), "summary": 1e-5},
			want: func(s *summary) { s.Domain, s.Username, s.Name, s.Summary = "1e+16", "0.5", "nan", "1e-05" }},
		// extra = dict(domain=7, username=True)
		{name: "int and bool to str", extra: map[string]any{"domain": int64(7), "username": true},
			want: func(s *summary) { s.Domain, s.Username = "7", "True" }},
		// extra = dict(admin_password=5) gives b"5"
		{name: "number to bytes", extra: map[string]any{"admin_password": int64(5)},
			want: func(s *summary) { s.AdminPassword = "5" }},
		// extra = dict(https="No", debug="Y")
		{name: "bool texts", extra: map[string]any{"https": "No", "debug": "Y"},
			want: func(s *summary) { s.HTTPS, s.Debug = false, true }},
		// extra = dict(https=0, debug=1.0)
		{name: "numbers to bool", extra: map[string]any{"https": int64(0), "debug": 1.0},
			want: func(s *summary) { s.HTTPS, s.Debug = false, true }},
		// extra = dict(inbox_retention_days=" 7 ", session_timeout="1_0")
		{name: "int texts", extra: map[string]any{"inbox_retention_days": " 7 ", "session_timeout": "1_0"},
			want: func(s *summary) { s.InboxRetentionDays, s.SessionTimeout = 7, 10 }},
		// extra = dict(inbox_retention_days="1_0_0", session_timeout="-1_0")
		{name: "int texts with underscores", extra: map[string]any{"inbox_retention_days": "1_0_0", "session_timeout": "-1_0"},
			want: func(s *summary) { s.InboxRetentionDays, s.SessionTimeout = 100, -10 }},
		// extra = dict(inbox_retention_days=1.5)
		{name: "float to int", extra: map[string]any{"inbox_retention_days": 1.5},
			want: func(s *summary) { s.InboxRetentionDays = 1 }},
		// extra = dict(trusted_hosts=[1, 2.5, True])
		{name: "numbers in a list", extra: map[string]any{"trusted_hosts": []any{int64(1), 2.5, true}},
			want: func(s *summary) { s.TrustedHosts = []string{"1", "2.5", "True"} }},
		// extra = dict(privacy_replace=[dict(domain="a", replace_by="b")],
		//              blocked_servers=[dict(hostname="h", reason=3), dict(hostname="i")],
		//              metadata=[dict(key="k", value="v")])
		{name: "tables", extra: map[string]any{
			"privacy_replace": []map[string]any{{"domain": "a", "replace_by": "b"}},
			"blocked_servers": []map[string]any{{"hostname": "h", "reason": int64(3)}, {"hostname": "i"}},
			"metadata":        []map[string]any{{"key": "k", "value": "v"}},
		}, want: func(s *summary) {
			s.Tables = "[{Domain:a ReplaceBy:b}] [{Key:k Value:v}] h:3 i:<nil>"
		}},
		// extra = dict(trusted_hosts="abc") raises type_error.list at ("trusted_hosts",)
		{name: "str for list", extra: map[string]any{"trusted_hosts": "abc"}, wantErr: "trusted_hosts: "},
		// extra = dict(trusted_hosts=["a", None]) raises type_error.none.not_allowed at ("trusted_hosts", 1).
		// TOML has no null, so the Go value is nil.
		{name: "None in a list", extra: map[string]any{"trusted_hosts": []any{"a", nil}}, wantErr: "trusted_hosts[1]: "},
		// extra = dict(https=2) and extra = dict(debug="maybe") raise type_error.bool
		{name: "bad bool", extra: map[string]any{"https": int64(2)}, wantErr: "https: "},
		{name: "bad bool text", extra: map[string]any{"debug": "maybe"}, wantErr: "debug: "},
		// extra = dict(inbox_retention_days="1__0"), "_1" and "1_" raise type_error.integer
		{name: "int text with two underscores", extra: map[string]any{"inbox_retention_days": "1__0"}, wantErr: "inbox_retention_days: "},
		{name: "int text with a leading underscore", extra: map[string]any{"inbox_retention_days": "_1"}, wantErr: "inbox_retention_days: "},
		{name: "int text with a trailing underscore", extra: map[string]any{"inbox_retention_days": "1_"}, wantErr: "inbox_retention_days: "},
		// extra = dict(admin_password=[1]) raises type_error.bytes
		{name: "list for bytes", extra: map[string]any{"admin_password": []any{int64(1)}}, wantErr: "admin_password: "},
		// extra = dict(privacy_replace=[dict(domain="a")]) raises value_error.missing at
		// ("privacy_replace", 0, "replace_by")
		{name: "missing key in a table", extra: map[string]any{"privacy_replace": []map[string]any{{"domain": "a"}}},
			wantErr: "privacy_replace[0].replace_by: field required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := map[string]any{"domain": "d", "username": "u", "admin_password": "x", "name": "n",
				"summary": "s", "https": true, "secret": "k"}
			maps.Copy(raw, tt.extra)
			got, err := config.ParseConfig(raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseConfig() error = %v, want an error with %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := summary{"d", "u", "n", "s", "x", true, false, 15, 3600 * 24 * 3, []string{"127.0.0.1"}, "[] []"}
			tt.want(&want)
			if diff := cmp.Diff(want, summarize(got)); diff != "" {
				t.Errorf("ParseConfig() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
