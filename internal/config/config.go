// Translated from app/config.py.

// Package config holds the configuration of the instance, the values that the
// original calculates when it loads app/config.py, and the token serializer.
package config

import (
	"bytes"
	"compress/zlib"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"golang.org/x/crypto/bcrypt"

	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/form"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/markdown"
	"github.com/nevkontakte/microblog.go/internal/static"
	"github.com/nevkontakte/microblog.go/internal/version"
)

// The values that the original calculates at import time. Init sets them.
var (
	RootDir       string
	configFile    string
	VersionCommit string
	// CSSHash forces the browser to load the CSS again when the CSS changes.
	CSSHash string
	// JSHash forces the browser to load the JS again when the JS changes.
	JSHash      string
	movedToFile string
	Version     string
	UserAgent   string
)

// APContentType is the content type of ActivityPub objects.
const APContentType = "application/activity+json"

// privacyReplace is the model _PrivacyReplace.
type privacyReplace struct {
	Domain    string `toml:"domain"`
	ReplaceBy string `toml:"replace_by"`
}

// profileMetadata is the model _ProfileMetadata.
type profileMetadata struct {
	Key   string `toml:"key"`
	Value string `toml:"value"`
}

// blockedServer is the model _BlockedServer.
type blockedServer struct {
	Hostname string  `toml:"hostname"`
	Reason   *string `toml:"reason"`
}

// Config is the content of data/profile.toml.
type Config struct {
	Domain   string `toml:"domain"`
	Username string `toml:"username"`
	// AdminPassword is a bcrypt hash. The original has the type bytes.
	AdminPassword             string            `toml:"admin_password"`
	Name                      string            `toml:"name"`
	Summary                   string            `toml:"summary"`
	HTTPS                     bool              `toml:"https"`
	IconURL                   *string           `toml:"icon_url"`
	ImageURL                  *string           `toml:"image_url"`
	Secret                    string            `toml:"secret"`
	Debug                     bool              `toml:"debug"`
	TrustedHosts              []string          `toml:"trusted_hosts"`
	ManuallyApprovesFollowers bool              `toml:"manually_approves_followers"`
	PrivacyReplace            []privacyReplace  `toml:"privacy_replace"`
	Metadata                  []profileMetadata `toml:"metadata"`
	CodeHighlightingTheme     string            `toml:"code_highlighting_theme"`
	BlockedServers            []blockedServer   `toml:"blocked_servers"`
	CustomFooter              *string           `toml:"custom_footer"`
	Emoji                     *string           `toml:"emoji"`
	AlsoKnownAs               *string           `toml:"also_known_as"`

	HidesFollowers bool `toml:"hides_followers"`
	HidesFollowing bool `toml:"hides_following"`

	InboxRetention Duration[Days] `toml:"inbox_retention_days"`

	CustomContentSecurityPolicy *string `toml:"custom_content_security_policy"`

	WebfingerDomain *string `toml:"webfinger_domain"`

	// Config items to make tests easier.
	SQLAlchemyDatabase *string `toml:"sqlalchemy_database"`
	KeyPath            *string `toml:"key_path"`

	SessionTimeout Duration[Seconds] `toml:"session_timeout"`
	CSRFTokenExp   Duration[Seconds] `toml:"csrf_token_exp"`

	DisabledNotifications []string `toml:"disabled_notifications"`

	// ID is set only when the app is served on a non-root path.
	ID *string `toml:"id"`
}

// Duration is a duration that profile.toml gives as an integer number of units, for
// example Duration[Seconds].
type Duration[U Unit] struct{ time.Duration }

// Unit is the unit of a Duration.
type Unit interface{ Size() time.Duration }

// Seconds and Days are the units of the durations in profile.toml.
type (
	Seconds struct{}
	Days    struct{}
)

func (Seconds) Size() time.Duration { return time.Second }
func (Days) Size() time.Duration    { return 24 * time.Hour }

// UnmarshalTOML reads an integer number of units. A time.Duration holds about 292 years,
// so a larger value is an error.
func (d *Duration[U]) UnmarshalTOML(v any) error {
	n, ok := v.(int64)
	if !ok {
		return fmt.Errorf("%v is not an integer", v)
	}
	var u U
	unit := int64(u.Size())
	if n > math.MaxInt64/unit || n < math.MinInt64/unit {
		return fmt.Errorf("%d is too large for a duration", n)
	}
	d.Duration = time.Duration(n * unit)
	return nil
}

// The values that the original calculates from CONFIG. Init sets them.
var (
	// Cfg is CONFIG in the original.
	Cfg                         *Config
	Domain                      string
	scheme                      string
	ID                          string
	Username                    string
	WebfingerDomain             string
	ManuallyApprovesFollowers   bool
	HidesFollowers              bool
	HidesFollowing              bool
	PrivacyReplace              map[string]string
	BlockedServers              map[string]struct{}
	AlsoKnownAs                 *string
	CustomContentSecurityPolicy *string
	InboxRetention              time.Duration // INBOX_RETENTION_DAYS in the original
	SessionTimeout              time.Duration
	CustomFooter                *string
	BaseURL                     string
	Debug                       bool
	DBPath                      string
	SQLAlchemyDatabaseURL       string
	KeyPath                     string
	Emojis                      string
	CodeHighlightingTheme       string
	MovedTo                     *string
	SessionSerializer           *URLSafeTimedSerializer
	CSRFSerializer              *URLSafeTimedSerializer
)

// NavBarItem is the tuple _NavBarItem, one link of the navigation bar.
type NavBarItem struct {
	// Path is the path of the link on this server, with a first "/".
	Path string
	// Title is the text of the link.
	Title string
}

// NavBarItems is a class with class attributes in the original. The port holds them in
// the variable NavBar.
type NavBarItems struct {
	ExtraNavbarItems []NavBarItem
	IndexNavbarItem  *NavBarItem
	NotesPath        string
}

// NavBar has the class attributes of NavBarItems. The port does not load custom routes
// (ADR 0004), so it keeps the default values. load_custom_routes is not ported.
var NavBar = NavBarItems{NotesPath: "/"}

// Init calculates the values that the original calculates at import time. It
// reads them in the order of the original.
func Init() error {
	root, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	// Path().resolve() follows the symbolic links.
	if RootDir, err = filepath.EvalSymlinks(root); err != nil {
		return err
	}

	configFile = "profile.toml"
	if f, ok := os.LookupEnv("MICROBLOGPUB_CONFIG_FILE"); ok {
		configFile = f
	}

	VersionCommit = version.GetVersionCommit()

	CSSHash = "none"
	cssData, err := fs.ReadFile(static.FS, "css/main.css")
	if err == nil {
		CSSHash = fmt.Sprintf("%x", md5.Sum(cssData))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read the embedded css/main.css: %w", err)
	}

	// TODO(port): read the JS from static.FS when the port of the route /static embeds
	// the scripts (ADR 0082). app/static does not exist next to the binary.
	JSHash = "none"
	// To keep things simple, we keep a single hash for the 3 files.
	var dat []byte
	found := true
	jsFiles := []string{"common.js", "common-admin.js", "new.js"}
	for _, j := range jsFiles {
		b, err := os.ReadFile(filepath.Join(RootDir, "app", "static", j))
		if errors.Is(err, fs.ErrNotExist) {
			found = false
			break
		}
		if err != nil {
			return err
		}
		dat = append(dat, b...)
	}
	if found {
		JSHash = fmt.Sprintf("%x", md5.Sum(dat))
	}

	movedToFile = filepath.Join(RootDir, "data", "moved_to.dat")

	Version = "2.0.0+" + VersionCommit
	UserAgent = "microblogpub/" + Version

	if Cfg, err = LoadConfig(); err != nil {
		return err
	}
	Domain = Cfg.Domain
	scheme = "http"
	if Cfg.HTTPS {
		scheme = "https"
	}
	ID = scheme + "://" + Domain

	// When running the app on a path, the ID maybe set by the config, but in this
	// case, a valid webfinger must be served on the root domain.
	if Cfg.ID != nil && *Cfg.ID != "" {
		ID = *Cfg.ID
	}
	Username = Cfg.Username

	// Allow to use @handle@webfinger-domain.tld while hosting the server at domain.tld.
	WebfingerDomain = Domain
	if Cfg.WebfingerDomain != nil && *Cfg.WebfingerDomain != "" {
		WebfingerDomain = *Cfg.WebfingerDomain
	}

	ManuallyApprovesFollowers = Cfg.ManuallyApprovesFollowers
	HidesFollowers = Cfg.HidesFollowers
	HidesFollowing = Cfg.HidesFollowing
	PrivacyReplace = nil
	if len(Cfg.PrivacyReplace) > 0 {
		PrivacyReplace = map[string]string{}
		for _, pr := range Cfg.PrivacyReplace {
			PrivacyReplace[pr.Domain] = pr.ReplaceBy
		}
	}

	BlockedServers = map[string]struct{}{}
	for _, server := range Cfg.BlockedServers {
		BlockedServers[server.Hostname] = struct{}{}
	}
	AlsoKnownAs = Cfg.AlsoKnownAs
	CustomContentSecurityPolicy = Cfg.CustomContentSecurityPolicy

	InboxRetention = Cfg.InboxRetention.Duration
	SessionTimeout = Cfg.SessionTimeout.Duration
	CustomFooter = nil
	if Cfg.CustomFooter != nil && *Cfg.CustomFooter != "" {
		footer := markdown.Markdown(strings.ReplaceAll(*Cfg.CustomFooter, "{version}", Version))
		CustomFooter = &footer
	}

	BaseURL = ID
	Debug = Cfg.Debug
	DBPath = filepath.Join(RootDir, "data", "microblogpub.db")
	if Cfg.SQLAlchemyDatabase != nil && *Cfg.SQLAlchemyDatabase != "" {
		DBPath = *Cfg.SQLAlchemyDatabase
	}
	SQLAlchemyDatabaseURL = "sqlite:///" + DBPath
	KeyPath = filepath.Join(RootDir, "data", "key.pem")
	if Cfg.KeyPath != nil && *Cfg.KeyPath != "" {
		// pathlib keeps an absolute right-hand path as it is.
		KeyPath = *Cfg.KeyPath
		if !filepath.IsAbs(KeyPath) {
			KeyPath = filepath.Join(RootDir, KeyPath)
		}
	}
	Emojis = "😺 😸 😹 😻 😼 😽 🙀 😿 😾"
	if Cfg.Emoji != nil && *Cfg.Emoji != "" {
		Emojis = *Cfg.Emoji
	}

	if err := emoji.LoadEmojis(RootDir, BaseURL); err != nil {
		return err
	}

	CodeHighlightingTheme = Cfg.CodeHighlightingTheme

	if MovedTo, err = getMovedTo(); err != nil {
		return err
	}

	SessionSerializer = NewURLSafeTimedSerializer(Cfg.Secret, ID+".session")
	CSRFSerializer = NewURLSafeTimedSerializer(Cfg.Secret, ID+".csrf")
	return nil
}

// getMovedTo gives nil when the file does not exist.
func getMovedTo() (*string, error) {
	b, err := os.ReadFile(movedToFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := string(b)
	return &s, nil
}

// SetMovedTo writes the file that holds the new address of the account.
func SetMovedTo(movedTo string) error {
	return os.WriteFile(movedToFile, []byte(movedTo), 0o666)
}

// LoadConfig reads data/profile.toml.
func LoadConfig() (*Config, error) {
	// pathlib keeps an absolute right-hand path as it is.
	path := configFile
	if !filepath.IsAbs(path) {
		path = filepath.Join(RootDir, "data", path)
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("Please run the configuration wizard, %s is missing", configFile)
	}
	if err != nil {
		return nil, err
	}
	return decodeConfig(string(b))
}

// defaultConfig has the default values of the fields of Config in the original.
func defaultConfig() *Config {
	return &Config{
		TrustedHosts:          []string{"127.0.0.1"},
		CodeHighlightingTheme: "friendly_grayscale",
		BlockedServers:        []blockedServer{},
		InboxRetention:        Duration[Days]{15 * 24 * time.Hour},
		SessionTimeout:        Duration[Seconds]{3 * 24 * time.Hour},
		CSRFTokenExp:          Duration[Seconds]{time.Hour},
		DisabledNotifications: []string{},
	}
}

// decodeConfig decodes the TOML text with the types of Config. It ignores the unknown
// keys and it reports each required field that is missing.
//
// It does not convert values as pydantic does: a TOML value of the wrong type is an error.
func decodeConfig(text string) (*Config, error) {
	cfg := defaultConfig()
	md, err := toml.Decode(text, cfg)
	if err != nil {
		return nil, err
	}

	if err := cfg.validate(md); err != nil {
		return nil, err
	}
	return cfg, nil
}

// validate reports each required field that is missing. The toml library has no
// required fields. pydantic refuses only a missing field, and the port also refuses an
// empty text, which no working configuration has (ADR 0040). For the boolean https, only
// the metadata tells a missing value from false.
func (c *Config) validate(md toml.MetaData) error {
	var errs []error
	require := func(ok bool, field string) {
		if !ok {
			errs = append(errs, fmt.Errorf("%s: field required", field))
		}
	}
	require(c.Domain != "", "domain")
	require(c.Username != "", "username")
	require(c.AdminPassword != "", "admin_password")
	require(c.Name != "", "name")
	require(c.Summary != "", "summary")
	require(md.IsDefined("https"), "https")
	require(c.Secret != "", "secret")
	for i, r := range c.PrivacyReplace {
		require(r.Domain != "", fmt.Sprintf("privacy_replace[%d].domain", i))
		require(r.ReplaceBy != "", fmt.Sprintf("privacy_replace[%d].replace_by", i))
	}
	for i, m := range c.Metadata {
		require(m.Key != "", fmt.Sprintf("metadata[%d].key", i))
		require(m.Value != "", fmt.Sprintf("metadata[%d].value", i))
	}
	for i, b := range c.BlockedServers {
		require(b.Hostname != "", fmt.Sprintf("blocked_servers[%d].hostname", i))
	}
	return errors.Join(errs...)
}

// IsActivityPubRequested tells if the Accept header asks for an ActivityPub type.
func IsActivityPubRequested(req *http.Request) bool {
	// TODO(post-parity): move this function to the package of the HTTP handlers. It is
	// content negotiation, not configuration (migration/post-parity/move-activitypub-check.md).
	acceptValue := req.Header.Get("Accept")
	if acceptValue == "" {
		return false
	}
	for _, val := range []string{
		"application/ld+json",
		"application/activity+json",
	} {
		if strings.HasPrefix(acceptValue, val) {
			return true
		}
	}

	return false
}

// VerifyPassword checks the password of the admin against its bcrypt hash. It returns an
// error when the hash is not valid: bcrypt.checkpw of the original raises ValueError
// ("Invalid salt"), which the login handler does not catch.
func VerifyPassword(pwd string) (bool, error) {
	err := bcrypt.CompareHashAndPassword([]byte(Cfg.AdminPassword), []byte(pwd))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	return err == nil, err
}

// GenerateCSRFToken makes a token with a random value.
func GenerateCSRFToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return CSRFSerializer.Dumps(hex.EncodeToString(b))
}

// VerifyCSRFToken is the dependency verify_csrf_token. It refuses a request
// with a token that is not valid.
func VerifyCSRFToken(csrfToken string, redirectURL string) error {
	pleaseTryAgain := "please try again"
	if redirectURL != "" {
		// BUG(port): redirectURL is not escaped. The HTML error page shows it as HTML.
		pleaseTryAgain = `<a href="` + redirectURL + `">please try again</a>`
	}
	if _, err := CSRFSerializer.Loads(csrfToken, Cfg.CSRFTokenExp.Duration); err != nil {
		slog.Error("Failed to verify CSRF token", "error", err)
		return &httperror.ServerError{
			Status: 403,
			Detail: "The security token has expired, " + pleaseTryAgain,
		}
	}
	return nil
}

// CSRFMiddleware returns the middleware of VerifyCSRFToken. It parses the form of the
// request, and passes a request with a valid form field "csrf_token" to the next
// handler. The optional field "redirect_url" is the target of the link on the error page.
//
// writeError writes the response for an error. A body that does not parse gives an
// *httperror.ServerError with the status 400. A missing or empty token gives a
// *form.ValidationError. An invalid token gives the error of VerifyCSRFToken, wrapped.
func CSRFMiddleware(
	writeError func(w http.ResponseWriter, r *http.Request, err error),
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			err := r.ParseMultipartForm(form.MaxMemory)
			if err != nil && !errors.Is(err, http.ErrNotMultipart) {
				writeError(w, r, &httperror.ServerError{
					Status: http.StatusBadRequest,
					Detail: "There was an error parsing the body",
				})
				return
			}
			// The last value of a field wins, as in Starlette.
			var csrfToken, redirectURL string
			if values := r.PostForm["csrf_token"]; len(values) > 0 {
				csrfToken = values[len(values)-1]
			}
			if csrfToken == "" {
				writeError(w, r, &form.ValidationError{Errors: []form.FieldError{{
					Loc:  []any{"body", "csrf_token"},
					Msg:  "field required",
					Type: "value_error.missing",
				}}})
				return
			}
			if values := r.PostForm["redirect_url"]; len(values) > 0 {
				redirectURL = values[len(values)-1]
			}
			if err := VerifyCSRFToken(csrfToken, redirectURL); err != nil {
				writeError(w, r, fmt.Errorf("verify the CSRF token of the request: %w", err))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// HMACSHA256 gives a new HMAC with SHA-256 and the secret of the instance.
func HMACSHA256() hash.Hash {
	return hmac.New(sha256.New, []byte(Cfg.Secret))
}

// TODO(post-parity): move the serializer to a package of its own, or use a compatible
// third-party package in its place (migration/post-parity/extract-itsdangerous.md).

// URLSafeTimedSerializer is the port of itsdangerous 2.1.2's class of the same name,
// with its default settings: a compact JSON payload, zlib compression when it is
// shorter, base64url, a timestamp, and an HMAC-SHA1 signature with the key of
// "django-concat". The tokens are the same as the tokens of the original, except for
// the bytes of a compressed payload, which depend on the zlib of Go.
type URLSafeTimedSerializer struct {
	Secret string
	Salt   string
	// Now gives the time of a token. NewURLSafeTimedSerializer sets it to time.Now.
	Now func() time.Time
}

// NewURLSafeTimedSerializer makes a serializer with the secret and the salt.
func NewURLSafeTimedSerializer(secret string, salt string) *URLSafeTimedSerializer {
	return &URLSafeTimedSerializer{Secret: secret, Salt: salt, Now: time.Now}
}

// signature gives the HMAC-SHA1 of the value. The key is the SHA-1 of the salt, the
// text "signer" and the secret.
func (s *URLSafeTimedSerializer) signature(value string) []byte {
	keyHash := sha1.Sum([]byte(s.Salt + "signer" + s.Secret))
	mac := hmac.New(sha1.New, keyHash[:])
	mac.Write([]byte(value))
	return mac.Sum(nil)
}

// base64Decode ignores the missing padding, as itsdangerous does.
func base64Decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// Dumps gives the signed token of obj. obj is any value that encoding/json can encode, and
// Loads gives it back as encoding/json decodes it into an any. The token is the same as
// the token of the original only when the JSON is the same as the JSON of itsdangerous. The
// JSON is different when obj is a map with more than one key (Go sorts the keys), a string
// with U+2028 or U+2029 (Go writes an escape), or a float (the format can be different).
// The two implementations load the tokens of each other in all of these cases.
func (s *URLSafeTimedSerializer) Dumps(obj any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(obj); err != nil {
		return "", err
	}

	payload := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	isCompressed := false
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write(payload); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	if zbuf.Len() < len(payload)-1 {
		payload = zbuf.Bytes()
		isCompressed = true
	}
	base64d := base64.RawURLEncoding.EncodeToString(payload)
	if isCompressed {
		base64d = "." + base64d
	}

	var tsBuf [8]byte
	binary.BigEndian.PutUint64(tsBuf[:], uint64(s.Now().Unix()))
	value := base64d + "." + base64.RawURLEncoding.EncodeToString(bytes.TrimLeft(tsBuf[:], "\x00"))
	return value + "." + base64.RawURLEncoding.EncodeToString(s.signature(value)), nil
}

// cutLast is strings.Cut at the last sep. It is Python's s.rsplit(sep, 1).
func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// Loads checks the token and gives its object. It returns an error for each kind of bad
// token. The original raises an error of another class for each kind, and no caller
// tells them apart. Each caller passes max_age, so it is not optional here.
func (s *URLSafeTimedSerializer) Loads(token string, maxAge time.Duration) (any, error) {
	value, sig, ok := cutLast(token, ".")
	if !ok {
		return nil, errors.New("No '.' found in value")
	}
	sigBytes, err := base64Decode(sig)
	if err != nil || !hmac.Equal(sigBytes, s.signature(value)) {
		return nil, fmt.Errorf("Signature %q does not match", sig)
	}

	payload, tsText, ok := cutLast(value, ".")
	if !ok {
		return nil, errors.New("timestamp missing")
	}
	tsBytes, err := base64Decode(tsText)
	if err != nil || len(tsBytes) > 8 {
		return nil, errors.New("Malformed timestamp")
	}
	var tsBuf [8]byte
	copy(tsBuf[8-len(tsBytes):], tsBytes)
	signedAt := time.Unix(int64(binary.BigEndian.Uint64(tsBuf[:])), 0)

	// itsdangerous counts whole seconds.
	now := s.Now().Truncate(time.Second)
	if signedAt.After(now) {
		return nil, errors.New("Signature age is less than 0 seconds")
	}
	if age := now.Sub(signedAt); age > maxAge {
		return nil, fmt.Errorf("Signature age %v > %v", age, maxAge)
	}

	decompress := strings.HasPrefix(payload, ".")
	payload = strings.TrimPrefix(payload, ".")
	raw, err := base64Decode(payload)
	if err != nil {
		return nil, fmt.Errorf("Could not base64 decode the payload: %w", err)
	}
	if decompress {
		zr, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("Could not zlib decompress the payload: %w", err)
		}
		if raw, err = io.ReadAll(zr); err != nil {
			return nil, fmt.Errorf("Could not zlib decompress the payload: %w", err)
		}
	}
	if !utf8.Valid(raw) {
		return nil, errors.New("Could not load the payload: it is not UTF-8")
	}
	var obj any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("Could not load the payload: %w", err)
	}
	return obj, nil
}

// PORT STATUS: confidence=medium todos=1
