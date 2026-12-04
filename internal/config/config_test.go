package config

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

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
		InboxRetentionDays:    15,
		SessionTimeout:        3 * 24 * 3600,
		CSRFTokenExp:          3600,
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
			InboxRetentionDays:          30,
			CustomContentSecurityPolicy: ptr("default-src 'self'"),
			WebfingerDomain:             ptr("example.org"),
			SQLAlchemyDatabase:          ptr("/tmp/db.sqlite"),
			KeyPath:                     ptr("/tmp/key.pem"),
			SessionTimeout:              60,
			CSRFTokenExp:                120,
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
		{name: "unknown key", text: base + "no_such_key = 1\n", want: minimal()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeConfig(tt.text)
			if len(tt.wantErr) > 0 {
				if err == nil {
					t.Fatalf("decodeConfig() = %+v, want an error", got)
				}
				for _, part := range tt.wantErr {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("decodeConfig() error = %q, want it to have %q", err, part)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("decodeConfig() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
