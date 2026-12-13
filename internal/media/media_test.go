// Translated from app/media.py.

package media

import (
	"errors"
	"testing"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
)

// The probes use the environment of the original, with the secret "s3cret":
//
//	hm = hmac.new(b"s3cret", digestmod=hashlib.sha256)
//	hm.update(f"{expires}".encode()); hm.update(b"|"); hm.update(url.encode())
//	base64.urlsafe_b64encode(hm.digest()).decode()
//	base64.urlsafe_b64encode(url.encode()).decode()
var probes = []struct {
	name    string
	expires int
	url     string
	sig     string
	encoded string
}{
	{"ascii", 20441, "https://example.com/a.png", "HTlRnqGrv8x6SVsncdF9IowpkIoHuff2jtIqaMRsRXo=", "aHR0cHM6Ly9leGFtcGxlLmNvbS9hLnBuZw=="},
	{"non-ASCII and query", 20448, "https://ex.org/é?x=1&y=2", "6mBLDPnKs7HpoyIkIkT-1yBjkZtoHS74B3hSub_3p2E=", "aHR0cHM6Ly9leC5vcmcvw6k_eD0xJnk9Mg=="},
}

const baseURL = "https://me.example"

// periodStart gives the start of the period with the number n, as the URL holds it.
func periodStart(n int) time.Time {
	return time.Unix(0, 0).Add(time.Duration(n) * ExpiryPeriod)
}

// setup sets the configuration and the clock, and restores them after the test. The
// clock is a time inside the given period.
func setup(t *testing.T, inPeriod int) {
	t.Helper()
	// TODO(post-parity): pass the configuration to the package as a dependency, not in
	// global variables (migration/post-parity/config-as-dependency.md).
	oldCfg, oldBase, oldNow := config.Cfg, config.BaseURL, now
	t.Cleanup(func() { config.Cfg, config.BaseURL, now = oldCfg, oldBase, oldNow })
	config.Cfg = &config.Config{Secret: "s3cret"}
	config.BaseURL = baseURL
	at := periodStart(inPeriod).Add(5 * time.Hour)
	now = func() time.Time { return at }
}

func TestProxiedMediaSig(t *testing.T) {
	setup(t, 20434)
	for _, tc := range probes {
		t.Run(tc.name, func(t *testing.T) {
			if got := proxiedMediaSig(periodStart(tc.expires), tc.url); got != tc.sig {
				t.Errorf("proxiedMediaSig() = %q, want %q", got, tc.sig)
			}
		})
	}
}

func TestVerifyProxiedMediaSig(t *testing.T) {
	good := probes[0]
	tests := []struct {
		name    string
		period  int
		sig     string
		wantErr bool
	}{
		{"valid", 20400, good.sig, false},
		{"last valid period", 20441, good.sig, false},
		{"expired", 20442, good.sig, true},
		{"wrong signature", 20400, probes[1].sig, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setup(t, tc.period)
			err := VerifyProxiedMediaSig(periodStart(good.expires), good.url, tc.sig)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("got error %v, want none", err)
				}
				return
			}
			var invalid *InvalidProxySignatureError
			if !errors.As(err, &invalid) {
				t.Fatalf("got error %v, want an InvalidProxySignatureError", err)
			}
			if want := "invalid or expired media"; err.Error() != want {
				t.Errorf("error text = %q, want %q", err.Error(), want)
			}
		})
	}
}

func TestProxiedMediaURL(t *testing.T) {
	setup(t, 20434)
	got := ProxiedMediaURL(probes[0].url)
	want := baseURL + "/proxy/media/20441/" + probes[0].sig + "/" + probes[0].encoded
	if got != want {
		t.Errorf("ProxiedMediaURL() = %q, want %q", got, want)
	}
}

func TestProxiedMediaURLOfOwnURL(t *testing.T) {
	setup(t, 20434)
	url := baseURL + "/static/a.png"
	if got := ProxiedMediaURL(url); got != url {
		t.Errorf("ProxiedMediaURL() = %q, want %q", got, url)
	}
}

func TestResizedMediaURL(t *testing.T) {
	setup(t, 20434)
	got := ResizedMediaURL(probes[0].url, SizeIcon)
	want := baseURL + "/proxy/media/20441/" + probes[0].sig + "/" + probes[0].encoded + "/50"
	if got != want {
		t.Errorf("ResizedMediaURL() = %q, want %q", got, want)
	}
	own := baseURL + "/static/a.png"
	if got := ResizedMediaURL(own, SizeImage); got != own {
		t.Errorf("ResizedMediaURL() of own URL = %q, want %q", got, own)
	}
}

func TestResizedMediaURLPanicsOnUnsupportedSize(t *testing.T) {
	setup(t, 20434)
	defer func() {
		if got, want := recover(), "Unsupported resize 100"; got != want {
			t.Errorf("panic = %v, want %q", got, want)
		}
	}()
	ResizedMediaURL(probes[0].url, Size(100))
}
