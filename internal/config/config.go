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
	"strconv"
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
	Domain    string
	ReplaceBy string
}

// profileMetadata is the model _ProfileMetadata.
type profileMetadata struct {
	Key   string
	Value string
}

// blockedServer is the model _BlockedServer.
type blockedServer struct {
	Hostname string
	Reason   *string
}

// Config is the content of data/profile.toml.
type Config struct {
	Domain   string
	Username string
	// AdminPassword is a bcrypt hash. The original has the type bytes.
	AdminPassword             string
	Name                      string
	Summary                   string
	HTTPS                     bool
	IconURL                   *string
	ImageURL                  *string
	Secret                    string
	Debug                     bool
	TrustedHosts              []string
	ManuallyApprovesFollowers bool
	PrivacyReplace            []privacyReplace
	Metadata                  []profileMetadata
	CodeHighlightingTheme     string
	BlockedServers            []blockedServer
	CustomFooter              *string
	Emoji                     *string
	AlsoKnownAs               *string

	HidesFollowers bool
	HidesFollowing bool

	InboxRetentionDays int

	CustomContentSecurityPolicy *string

	WebfingerDomain *string

	// Config items to make tests easier.
	SQLAlchemyDatabase *string
	KeyPath            *string

	// SessionTimeout is in seconds.
	SessionTimeout int
	CSRFTokenExp   int

	DisabledNotifications []string

	// ID is set only when the app is served on a non-root path.
	ID *string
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
	var raw map[string]any
	if _, err := toml.Decode(string(b), &raw); err != nil {
		return nil, err
	}
	return ParseConfig(raw)
}

// ParseConfig makes a Config from the decoded TOML. It converts and checks each value
// as pydantic 1.10 does for the models of the original, and it ignores the unknown keys.
// It reports every field that fails, each with its path in the text of the error.
func ParseConfig(raw map[string]any) (*Config, error) {
	p := &parser{}
	cfg := &Config{}
	cfg.Domain, _ = p.str(raw, "", "domain", true, false)
	cfg.Username, _ = p.str(raw, "", "username", true, false)
	cfg.AdminPassword, _ = p.str(raw, "", "admin_password", true, true)
	cfg.Name, _ = p.str(raw, "", "name", true, false)
	cfg.Summary, _ = p.str(raw, "", "summary", true, false)
	cfg.HTTPS = p.boolean(raw, "", "https", true, false)
	cfg.IconURL = p.optStr(raw, "", "icon_url")
	cfg.ImageURL = p.optStr(raw, "", "image_url")
	cfg.Secret, _ = p.str(raw, "", "secret", true, false)
	cfg.Debug = p.boolean(raw, "", "debug", false, false)
	cfg.TrustedHosts = p.strList(raw, "", "trusted_hosts", []string{"127.0.0.1"})
	cfg.ManuallyApprovesFollowers = p.boolean(raw, "", "manually_approves_followers", false, false)
	if tables, ok := p.tables(raw, "", "privacy_replace"); ok {
		cfg.PrivacyReplace = []privacyReplace{}
		for i, t := range tables {
			var r privacyReplace
			l := fmt.Sprintf("privacy_replace[%d]", i)
			r.Domain, _ = p.str(t, l, "domain", true, false)
			r.ReplaceBy, _ = p.str(t, l, "replace_by", true, false)
			cfg.PrivacyReplace = append(cfg.PrivacyReplace, r)
		}
	}
	if tables, ok := p.tables(raw, "", "metadata"); ok {
		cfg.Metadata = []profileMetadata{}
		for i, t := range tables {
			var m profileMetadata
			l := fmt.Sprintf("metadata[%d]", i)
			m.Key, _ = p.str(t, l, "key", true, false)
			m.Value, _ = p.str(t, l, "value", true, false)
			cfg.Metadata = append(cfg.Metadata, m)
		}
	}
	cfg.CodeHighlightingTheme = "friendly_grayscale"
	if s, ok := p.str(raw, "", "code_highlighting_theme", false, false); ok {
		cfg.CodeHighlightingTheme = s
	}
	cfg.BlockedServers = []blockedServer{}
	if tables, ok := p.tables(raw, "", "blocked_servers"); ok {
		for i, t := range tables {
			var s blockedServer
			l := fmt.Sprintf("blocked_servers[%d]", i)
			s.Hostname, _ = p.str(t, l, "hostname", true, false)
			s.Reason = p.optStr(t, l, "reason")
			cfg.BlockedServers = append(cfg.BlockedServers, s)
		}
	}
	cfg.CustomFooter = p.optStr(raw, "", "custom_footer")
	cfg.Emoji = p.optStr(raw, "", "emoji")
	cfg.AlsoKnownAs = p.optStr(raw, "", "also_known_as")
	cfg.HidesFollowers = p.boolean(raw, "", "hides_followers", false, false)
	cfg.HidesFollowing = p.boolean(raw, "", "hides_following", false, false)
	cfg.InboxRetentionDays = p.integer(raw, "", "inbox_retention_days", 15)
	cfg.CustomContentSecurityPolicy = p.optStr(raw, "", "custom_content_security_policy")
	cfg.WebfingerDomain = p.optStr(raw, "", "webfinger_domain")
	cfg.SQLAlchemyDatabase = p.optStr(raw, "", "sqlalchemy_database")
	cfg.KeyPath = p.optStr(raw, "", "key_path")
	cfg.SessionTimeout = p.integer(raw, "", "session_timeout", 3600*24*3)
	cfg.CSRFTokenExp = p.integer(raw, "", "csrf_token_exp", 3600)
	cfg.DisabledNotifications = p.strList(raw, "", "disabled_notifications", []string{})
	cfg.ID = p.optStr(raw, "", "id")
	if err := errors.Join(p.errs...); err != nil {
		return nil, err
	}
	return cfg, nil
}

// parser collects the errors of ParseConfig. Its methods are the validators of
// pydantic 1.10 for the field types of Config. A path is the names of the fields and the
// indexes of the lists, for example "privacy_replace[0].domain".
type parser struct {
	errs []error
}

// path gives the path of a key inside the path loc of a table.
func path(loc, key string) string {
	if loc == "" {
		return key
	}
	return loc + "." + key
}

func (p *parser) fail(field, msg string) {
	p.errs = append(p.errs, fmt.Errorf("%s: %s", field, msg))
}

// get gives the value of a key. A missing key is an error when the field is required.
func (p *parser) get(raw map[string]any, loc, key string, required bool) (any, bool) {
	v, ok := raw[key]
	if !ok && required {
		p.fail(path(loc, key), "field required")
	}
	return v, ok
}

// pyStr is pydantic's str validator. It converts a number to its Python text.
func pyStr(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case int64:
		return strconv.FormatInt(v, 10), true
	case bool:
		if v {
			return "True", true
		}
		return "False", true
	case float64:
		switch {
		case math.IsNaN(v):
			return "nan", true
		case math.IsInf(v, 1):
			return "inf", true
		case math.IsInf(v, -1):
			return "-inf", true
		}
		// Python's repr uses the exponent form for an exponent under -4 or over 15.
		if e := math.Abs(v); e == 0 || (e >= 1e-4 && e < 1e16) {
			s := strconv.FormatFloat(v, 'f', -1, 64)
			if !strings.Contains(s, ".") {
				s += ".0"
			}
			return s, true
		}
		return strconv.FormatFloat(v, 'e', -1, 64), true
	}
	return "", false
}

// pyInt is pydantic's int validator: int(v) for a number, a bool or a str.
//
// TODO(port): Python's int is not limited to 64 bits, so int(1e30) and a text of more than
// 19 digits work there, and Go gives an error. Python's int(str) also accepts the decimal
// digits of other scripts. Open question: how to hold a value that does not fit in an int.
func pyInt(v any) (int, bool) {
	switch v := v.(type) {
	case int64:
		return int(v), true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) >= 1<<63 {
			return 0, false
		}
		return int(v), true
	case string:
		n, err := strconv.Atoi(removeDigitUnderscores(strings.TrimSpace(v)))
		return n, err == nil
	}
	return 0, false
}

// removeDigitUnderscores removes each underscore that sits between two digits. Python's
// int() accepts one underscore there, and nowhere else.
func removeDigitUnderscores(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		isDigit := func(j int) bool { return j >= 0 && j < len(s) && s[j] >= '0' && s[j] <= '9' }
		if s[i] != '_' || !isDigit(i-1) || !isDigit(i+1) {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// pyBool is pydantic's bool validator. A number must be equal to 0 or to 1. A text is
// compared in lower case.
func pyBool(v any) (bool, bool) {
	switch v := v.(type) {
	case bool:
		return v, true
	case int64:
		return v == 1, v == 0 || v == 1
	case float64:
		return v == 1, v == 0 || v == 1
	case string:
		switch strings.ToLower(v) {
		case "1", "on", "t", "true", "y", "yes":
			return true, true
		case "0", "off", "f", "false", "n", "no":
			return false, true
		}
	}
	return false, false
}

// str validates a field of type str, or of type bytes when asBytes is true.
func (p *parser) str(raw map[string]any, loc, key string, required, asBytes bool) (string, bool) {
	v, ok := p.get(raw, loc, key, required)
	if !ok {
		return "", false
	}
	s, ok := pyStr(v)
	switch {
	case ok:
	case asBytes:
		p.fail(path(loc, key), "byte type expected")
	default:
		p.fail(path(loc, key), "str type expected")
	}
	return s, ok
}

// optStr validates a field of type str | None. It gives nil for a missing key.
func (p *parser) optStr(raw map[string]any, loc, key string) *string {
	s, ok := p.str(raw, loc, key, false, false)
	if !ok {
		return nil
	}
	return &s
}

// boolean validates a field of type bool.
func (p *parser) boolean(raw map[string]any, loc, key string, required, def bool) bool {
	v, ok := p.get(raw, loc, key, required)
	if !ok {
		return def
	}
	b, ok := pyBool(v)
	if !ok {
		p.fail(path(loc, key), "value could not be parsed to a boolean")
	}
	return b
}

// integer validates a field of type int.
func (p *parser) integer(raw map[string]any, loc, key string, def int) int {
	v, ok := p.get(raw, loc, key, false)
	if !ok {
		return def
	}
	n, ok := pyInt(v)
	if !ok {
		p.fail(path(loc, key), "value is not a valid integer")
	}
	return n
}

// items gives the elements of a TOML array. BurntSushi/toml decodes an array of tables
// as a []map[string]any.
func items(v any) ([]any, bool) {
	switch v := v.(type) {
	case []any:
		return v, true
	case []map[string]any:
		out := make([]any, len(v))
		for i, t := range v {
			out[i] = t
		}
		return out, true
	}
	return nil, false
}

// strList validates a field of type list[str].
func (p *parser) strList(raw map[string]any, loc, key string, def []string) []string {
	v, ok := p.get(raw, loc, key, false)
	if !ok {
		return def
	}
	elems, ok := items(v)
	if !ok {
		p.fail(path(loc, key), "value is not a valid list")
		return def
	}
	list := []string{}
	for i, e := range elems {
		s, ok := pyStr(e)
		if !ok {
			p.fail(fmt.Sprintf("%s[%d]", path(loc, key), i), "str type expected")
		}
		list = append(list, s)
	}
	return list
}

// tables validates a field of type list[Model]. The result has a nil for an element that
// is not a table, so that the indexes stay the same.
func (p *parser) tables(raw map[string]any, loc, key string) ([]map[string]any, bool) {
	v, ok := p.get(raw, loc, key, false)
	if !ok {
		return nil, false
	}
	elems, ok := items(v)
	if !ok {
		p.fail(path(loc, key), "value is not a valid list")
		return nil, false
	}
	tables := make([]map[string]any, len(elems))
	for i, e := range elems {
		t, ok := e.(map[string]any)
		if !ok {
			p.fail(fmt.Sprintf("%s[%d]", path(loc, key), i), "value is not a valid dict")
			continue
		}
		tables[i] = t
	}
	return tables, true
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

// PORT STATUS: confidence=medium todos=2
