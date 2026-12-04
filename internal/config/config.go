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
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"golang.org/x/crypto/bcrypt"

	"github.com/nevkontakte/microblog.go/internal/emoji"
	"github.com/nevkontakte/microblog.go/internal/httperror"
	"github.com/nevkontakte/microblog.go/internal/markdown"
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

	InboxRetentionDays int `toml:"inbox_retention_days"`

	CustomContentSecurityPolicy *string `toml:"custom_content_security_policy"`

	WebfingerDomain *string `toml:"webfinger_domain"`

	// Config items to make tests easier.
	SQLAlchemyDatabase *string `toml:"sqlalchemy_database"`
	KeyPath            *string `toml:"key_path"`

	// SessionTimeout is in seconds.
	SessionTimeout int `toml:"session_timeout"`
	CSRFTokenExp   int `toml:"csrf_token_exp"`

	DisabledNotifications []string `toml:"disabled_notifications"`

	// ID is set only when the app is served on a non-root path.
	ID *string `toml:"id"`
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
	InboxRetentionDays          int
	SessionTimeout              int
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

// EmojiTpl is the emoji template for the front end.
const EmojiTpl = `<img src="{base_url}/static/twemoji/{filename}.svg" alt="{raw}" class="emoji">`

// navBarItem is the tuple _NavBarItem: a path and a title.
type navBarItem struct {
	Path  string
	Title string
}

// NavBarItems is a class with class attributes in the original. The port holds them in
// the variable NavBar.
type NavBarItems struct {
	ExtraNavbarItems []navBarItem
	IndexNavbarItem  *navBarItem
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

	// TODO(port): read the CSS and the JS from the embedded static FS (ADR 0011, ADR 0005)
	// when the files are embedded. app/static does not exist next to the binary.
	CSSHash = "none"
	cssData, err := os.ReadFile(filepath.Join(RootDir, "app", "static", "css", "main.css"))
	if err == nil {
		CSSHash = fmt.Sprintf("%x", md5.Sum(cssData))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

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

	InboxRetentionDays = Cfg.InboxRetentionDays
	SessionTimeout = Cfg.SessionTimeout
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
		InboxRetentionDays:    15,
		SessionTimeout:        3600 * 24 * 3,
		CSRFTokenExp:          3600,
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

	var errs []error
	for _, key := range []string{"domain", "username", "admin_password", "name", "summary", "https", "secret"} {
		if !md.IsDefined(key) {
			errs = append(errs, fmt.Errorf("%s: field required", key))
		}
	}

	// MetaData.IsDefined cannot look inside an array, so the tables come from a second decode.
	var raw map[string]any
	if _, err := toml.Decode(text, &raw); err != nil {
		return nil, err
	}
	errs = append(errs, missingKeys(raw, "privacy_replace", "domain", "replace_by")...)
	errs = append(errs, missingKeys(raw, "metadata", "key", "value")...)
	errs = append(errs, missingKeys(raw, "blocked_servers", "hostname")...)

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return cfg, nil
}

// missingKeys gives an error for each key that an element of the array of tables lacks.
func missingKeys(raw map[string]any, array string, keys ...string) []error {
	var errs []error
	tables, _ := raw[array].([]map[string]any)
	for i, table := range tables {
		for _, key := range keys {
			if _, ok := table[key]; !ok {
				errs = append(errs, fmt.Errorf("%s[%d].%s: field required", array, i, key))
			}
		}
	}
	return errs
}

// IsActivityPubRequested tells if the Accept header asks for an ActivityPub type.
func IsActivityPubRequested(req *http.Request) bool {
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
	// bcrypt uses only the first 72 bytes of a password. The bcrypt of Go uses all of them,
	// so cut the password here.
	b := []byte(pwd)
	if len(b) > 72 {
		b = b[:72]
	}
	err := bcrypt.CompareHashAndPassword([]byte(Cfg.AdminPassword), b)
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
	if _, err := CSRFSerializer.Loads(csrfToken, Cfg.CSRFTokenExp); err != nil {
		slog.Error("Failed to verify CSRF token", "error", err)
		return &httperror.ServerError{
			Status: 403,
			Detail: "The security token has expired, " + pleaseTryAgain,
		}
	}
	return nil
}

// HMACSHA256 gives a new HMAC with SHA-256 and the secret of the instance.
func HMACSHA256() hash.Hash {
	return hmac.New(sha256.New, []byte(Cfg.Secret))
}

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
	s += strings.Repeat("=", (4-len(s)%4)%4)
	return base64.URLEncoding.DecodeString(s)
}

// unescapeLineSeparators replaces the escapes \u2028 and \u2029 of encoding/json by the
// characters, which Python writes as they are.
func unescapeLineSeparators(js string) string {
	var b strings.Builder
	for i := 0; i < len(js); i++ {
		switch {
		case strings.HasPrefix(js[i:], `\u2028`):
			b.WriteString("\u2028")
			i += len(`\u2028`) - 1
		case strings.HasPrefix(js[i:], `\u2029`):
			b.WriteString("\u2029")
			i += len(`\u2029`) - 1
		case js[i] == '\\':
			// Keep an escape pair, such as \\, together.
			b.WriteString(js[i : i+2])
			i++
		default:
			b.WriteByte(js[i])
		}
	}
	return b.String()
}

// Dumps gives the signed token of the object.
func (s *URLSafeTimedSerializer) Dumps(obj any) (string, error) {
	// itsdangerous dumps the JSON with ensure_ascii=False (itsdangerous/_json.py), so
	// Python writes the characters that are not ASCII, and DEL, as they are.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(obj); err != nil {
		return "", err
	}

	payload := []byte(unescapeLineSeparators(strings.TrimSuffix(buf.String(), "\n")))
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

// Loads checks the token and gives its object. It returns an error for each kind of bad
// token. The original raises an error of another class for each kind, and no caller
// tells them apart. Each caller passes max_age, so it is not optional here.
func (s *URLSafeTimedSerializer) Loads(token string, maxAge int) (any, error) {
	i := strings.LastIndex(token, ".")
	if i < 0 {
		return nil, errors.New("No '.' found in value")
	}
	value, sig := token[:i], token[i+1:]
	sigBytes, err := base64Decode(sig)
	if err != nil || !hmac.Equal(sigBytes, s.signature(value)) {
		return nil, fmt.Errorf("Signature %q does not match", sig)
	}

	j := strings.LastIndex(value, ".")
	if j < 0 {
		return nil, errors.New("timestamp missing")
	}
	payload, tsText := value[:j], value[j+1:]
	tsBytes, err := base64Decode(tsText)
	if err != nil || len(tsBytes) > 8 {
		return nil, errors.New("Malformed timestamp")
	}
	var tsBuf [8]byte
	copy(tsBuf[8-len(tsBytes):], tsBytes)
	ts := binary.BigEndian.Uint64(tsBuf[:])

	now := s.Now().Unix()
	if ts > uint64(now) {
		return nil, errors.New("Signature age is less than 0 seconds")
	}
	if age := now - int64(ts); age > int64(maxAge) {
		return nil, fmt.Errorf("Signature age %d > %d seconds", age, maxAge)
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
