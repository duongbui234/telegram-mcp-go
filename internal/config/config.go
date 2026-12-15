// Package config reads every setting once, from the private .env file and the
// process environment, into one typed value. Nothing else in the program reads
// environment variables, so tests build a Config literal instead of mutating
// the process environment.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/joho/godotenv"
)

// Config is the whole runtime configuration. The zero value is usable in tests:
// every limit falls back to its documented default where the code reads it.
type Config struct {
	Dir string // private directory: .env, sessions, aliases, quotas, feed

	APIID   int
	APIHash string

	Transport      string // stdio, http or sse
	Host, Port     string
	HTTPToken      string
	AllowedHosts   string
	AllowedOrigins string

	ExposedTools   string // all, read-only or none with +/- edits
	ToolTimeout    time.Duration
	FloodThreshold time.Duration

	AllowedChats, BlockedChats, ReadStatusChats string

	SharedSessions bool

	Files  Files
	Events Events
	Phone  Phone
	Speech Speech

	AliasesFile    string
	PhoneQuotaFile string
	VideoMaxMB     int
	MediaBaseURL   string
	StreamGrant    string

	vars map[string]string
}

// Files configures which directories file tools may touch.
type Files struct {
	Roots          []string // command-line directories first, then TELEGRAM_ALLOWED_ROOTS
	ServerOnly     bool
	Fallback       bool
	RootsTimeout   time.Duration
	Extensions     map[string][]string
	DownloadSubdir string
}

// Events configures the incoming-message log and feed file.
type Events struct {
	Size     int
	FeedFile string
	Feed     bool
}

// Phone limits resolve_phone lookups per account.
type Phone struct {
	MaxPerDay   int
	MinInterval time.Duration
}

// Speech configures voice transcription.
type Speech struct {
	Mode, Engine, Language string
	WhisperModel           string
	OpenAIURL, OpenAIModel string
	OpenAIKey, GroqKey     string
	MaxMB                  map[string]int
	Timeout                time.Duration
}

// Account holds the settings that may differ per Telegram account label.
type Account struct {
	DeviceModel, SystemVersion, AppVersion string
	LangCode, SystemLangCode, LangPack     string
	ExpectedUsername                       string
	Proxy                                  Proxy
}

// Proxy is the raw MTProto proxy description of one account.
type Proxy struct{ Type, Host, Port, Username, Password, Secret, RDNS string }

// Session describes where one account's Telegram session lives.
type Session struct {
	Account, Name string
	Pool          []string
	Pooled        bool // strings came from TELEGRAM_SESSION_STRINGS
	Optional      bool
}

// Dir returns the private configuration directory.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", errors.New("Cannot locate user config")
	}
	return filepath.Join(base, "telegram-mcp-go"), nil
}

// Load reads dir/.env and overlays environ, which wins like a shell export.
func Load(dir string, environ []string) (Config, error) {
	vars, err := godotenv.Read(filepath.Join(dir, ".env"))
	if err != nil && !os.IsNotExist(err) {
		return Config{}, errors.New("Cannot load .env")
	}
	if vars == nil {
		vars = map[string]string{}
	}
	if runtime.GOOS == "windows" {
		// Windows environment names ignore case, as os.Getenv does there.
		upper := map[string]string{}
		for k, v := range vars {
			upper[strings.ToUpper(k)] = v
		}
		vars = upper
	}
	for _, pair := range environ {
		if k, v, ok := strings.Cut(pair, "="); ok {
			if runtime.GOOS == "windows" {
				k = strings.ToUpper(k)
			}
			vars[k] = v
		}
	}
	return parse(dir, vars)
}

func parse(dir string, vars map[string]string) (Config, error) {
	get := func(key, fallback string) string {
		if v, ok := vars[key]; ok {
			return v
		}
		return fallback
	}
	var errs []error
	integer := func(key string, def, lo, hi int) int {
		n, err := strconv.Atoi(get(key, strconv.Itoa(def)))
		if err != nil || n < lo || n > hi {
			errs = append(errs, fmt.Errorf("Invalid %s", key))
		}
		return n
	}
	secs := func(key string, def int) time.Duration {
		n, err := strconv.ParseInt(get(key, strconv.Itoa(def)), 10, 32)
		if err != nil {
			errs = append(errs, fmt.Errorf("Invalid %s", key))
		}
		return time.Duration(max(n, 0)) * time.Second
	}
	flag := func(key string) bool {
		b, err := strconv.ParseBool(get(key, "false"))
		if err != nil {
			errs = append(errs, fmt.Errorf("Invalid %s", key))
		}
		return b
	}
	c := Config{
		Dir:             dir,
		APIHash:         strings.TrimSpace(vars["TELEGRAM_API_HASH"]),
		Transport:       "stdio",
		Host:            get("MCP_HOST", "127.0.0.1"),
		Port:            get("MCP_PORT", "8765"),
		HTTPToken:       vars["TELEGRAM_MCP_HTTP_TOKEN"],
		AllowedHosts:    vars["MCP_ALLOWED_HOSTS"],
		AllowedOrigins:  vars["MCP_ALLOWED_ORIGINS"],
		ExposedTools:    get("TELEGRAM_EXPOSED_TOOLS", "all"),
		ToolTimeout:     secs("TELEGRAM_TOOL_TIMEOUT_SECONDS", 55),
		FloodThreshold:  secs("TELEGRAM_FLOOD_SLEEP_THRESHOLD", 60),
		AllowedChats:    vars["TELEGRAM_ALLOWED_CHAT_IDS"],
		BlockedChats:    vars["TELEGRAM_BLOCKED_CHAT_IDS"],
		ReadStatusChats: vars["TELEGRAM_READ_STATUS_CHAT_IDS"],
		AliasesFile:     get("TELEGRAM_ALIASES_FILE", filepath.Join(dir, "aliases.json")),
		PhoneQuotaFile:  get("TELEGRAM_RESOLVE_PHONE_STATE_FILE", filepath.Join(dir, "phone-quota.json")),
		VideoMaxMB:      integer("TELEGRAM_VIDEO_MAX_MB", 200, 1, 1<<30),
		MediaBaseURL:    strings.TrimRight(vars["TELEGRAM_MEDIA_BASE_URL"], "/"),
		StreamGrant:     vars["TELEGRAM_LOCAL_STREAM_GRANT"],
		vars:            vars,
	}
	if id, err := strconv.ParseInt(vars["TELEGRAM_API_ID"], 10, 32); err == nil {
		c.APIID = int(id)
	}
	switch get("TELEGRAM_SESSION_LOCK", "exclusive") {
	case "exclusive":
	case "shared":
		c.SharedSessions = true
	default:
		errs = append(errs, errors.New("Invalid TELEGRAM_SESSION_LOCK"))
	}
	c.Files = Files{
		Roots:          splitRoots(vars["TELEGRAM_ALLOWED_ROOTS"]),
		ServerOnly:     flag("TELEGRAM_SERVER_ROOTS_ONLY"),
		Fallback:       flag("TELEGRAM_ALLOW_SERVER_ROOTS_FALLBACK"),
		RootsTimeout:   secs("TELEGRAM_ROOTS_TIMEOUT_SECONDS", 5),
		DownloadSubdir: get("TELEGRAM_DOWNLOAD_SUBDIR", "downloads"),
	}
	var err error
	if c.Files.Extensions, err = extensions(vars["TELEGRAM_FILE_EXTENSIONS"]); err != nil {
		errs = append(errs, err)
	}
	c.Events = Events{
		Size:     integer("TELEGRAM_EVENT_LOG_SIZE", 2000, 0, 100000),
		FeedFile: get("TELEGRAM_EVENT_FEED_FILE", filepath.Join(dir, "incoming_feed.jsonl")),
		Feed:     flag("TELEGRAM_EVENT_FEED"),
	}
	c.Phone = Phone{
		MaxPerDay:   integer("TELEGRAM_RESOLVE_PHONE_MAX_PER_DAY", 0, 0, 1<<30),
		MinInterval: time.Duration(integer("TELEGRAM_RESOLVE_PHONE_MIN_INTERVAL_SECONDS", 0, 0, 1<<30)) * time.Second,
	}
	c.Speech = Speech{
		Mode:         get("TELEGRAM_TRANSCRIBE", "on-demand"),
		Engine:       strings.ToLower(vars["TELEGRAM_TRANSCRIBE_ENGINE"]),
		Language:     vars["TELEGRAM_TRANSCRIBE_LANGUAGE"],
		WhisperModel: get("TELEGRAM_TRANSCRIBE_WHISPER_MODEL", "small"),
		OpenAIURL:    strings.TrimRight(vars["TELEGRAM_TRANSCRIBE_OPENAI_URL"], "/"),
		OpenAIModel:  get("TELEGRAM_TRANSCRIBE_OPENAI_MODEL", "whisper-1"),
		OpenAIKey:    vars["TELEGRAM_TRANSCRIBE_OPENAI_API_KEY"],
		GroqKey:      vars["GROQ_API_KEY"],
		MaxMB: map[string]int{
			"openai": integer("TELEGRAM_TRANSCRIBE_OPENAI_MAX_MB", 25, 1, 1<<30),
			"groq":   integer("TELEGRAM_TRANSCRIBE_GROQ_MAX_MB", 25, 1, 1<<30),
		},
		Timeout: secs("TELEGRAM_TRANSCRIBE_TIMEOUT", 120),
	}
	if c.Speech.Timeout <= 0 {
		errs = append(errs, errors.New("Invalid TELEGRAM_TRANSCRIBE_TIMEOUT"))
	}
	return c, errors.Join(errs...)
}

// Has reports whether key was set in .env or the environment.
func (c Config) Has(key string) bool { _, ok := c.vars[key]; return ok }

// Account returns the settings of one label, preferring TELEGRAM_<KEY>_<LABEL>.
func (c Config) Account(label string) Account {
	get := func(key string) string {
		if v, ok := c.vars["TELEGRAM_"+key+"_"+strings.ToUpper(label)]; ok {
			return v
		}
		return c.vars["TELEGRAM_"+key]
	}
	return Account{
		DeviceModel: get("DEVICE_MODEL"), SystemVersion: get("SYSTEM_VERSION"), AppVersion: get("APP_VERSION"),
		LangCode: get("LANG_CODE"), SystemLangCode: get("SYSTEM_LANG_CODE"), LangPack: get("LANG_PACK"),
		ExpectedUsername: get("EXPECTED_USERNAME"),
		Proxy: Proxy{Type: get("PROXY_TYPE"), Host: get("PROXY_HOST"), Port: get("PROXY_PORT"), Username: get("PROXY_USERNAME"),
			Password: get("PROXY_PASSWORD"), Secret: get("PROXY_SECRET"), RDNS: get("PROXY_RDNS")},
	}
}

// Label normalises an account label the way environment suffixes are matched.
func Label(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "-", "_")
}

// SafeName reports whether s may name an account or a session file.
func SafeName(s string) bool {
	if len(s) == 0 || len(s) > 101 {
		return false
	}
	for i, r := range s {
		ok := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || i > 0 && (r == '.' || r == '-')
		if !ok {
			return false
		}
	}
	return true
}

// Sessions lists the configured accounts, or only login when it is set.
func (c Config) Sessions(login string) ([]Session, error) {
	accounts := map[string]Session{}
	for key, val := range c.vars {
		if val == "" {
			continue
		}
		for _, typ := range []string{"NAME", "STRING"} {
			suffix, ok := strings.CutPrefix(key, "TELEGRAM_SESSION_"+typ+"_")
			if !ok {
				continue
			}
			id := Label(suffix)
			if !SafeName(id) {
				return nil, errors.New("invalid account label")
			}
			s := accounts[id]
			s.Account = id
			if typ == "NAME" {
				s.Name = val
			} else {
				s.Pool = []string{val}
			}
			accounts[id] = s
		}
	}
	pooled := c.vars["TELEGRAM_SESSION_STRINGS"] != ""
	if _, ok := accounts["default"]; !ok {
		s := Session{Account: "default", Name: c.vars["TELEGRAM_SESSION_NAME"]}
		s.Pool = strings.FieldsFunc(c.vars["TELEGRAM_SESSION_STRINGS"], func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == ';' })
		if v := c.vars["TELEGRAM_SESSION_STRING"]; len(s.Pool) == 0 && v != "" {
			s.Pool = []string{v}
		}
		s.Optional = len(accounts) > 0 && len(s.Pool) == 0
		if !s.Optional || s.Name != "" || login == "default" {
			accounts["default"] = s
		}
	}
	if login != "" {
		if !SafeName(login) {
			return nil, errors.New("invalid label")
		}
		s := accounts[login]
		s.Account = login
		s.Optional = false
		s.Pooled = pooled
		return []Session{s}, nil
	}
	var result []Session
	for _, s := range accounts {
		s.Pooled = pooled
		result = append(result, s)
	}
	slices.SortFunc(result, func(a, b Session) int { return strings.Compare(a.Account, b.Account) })
	return result, nil
}

// splitRoots splits on , ; and : while keeping Windows drive letters intact.
func splitRoots(raw string) []string {
	var roots []string
	start := 0
	for i, r := range raw {
		if r == ':' && i == start+1 && i+1 < len(raw) && strings.ContainsAny(raw[i+1:i+2], "/\\") {
			continue
		}
		if r == ',' || r == ';' || r == ':' {
			roots = append(roots, strings.TrimSpace(raw[start:i]))
			start = i + 1
		}
	}
	if raw != "" {
		roots = append(roots, strings.TrimSpace(raw[start:]))
	}
	return roots
}

func extensions(raw string) (map[string][]string, error) {
	result := map[string][]string{}
	if raw == "" {
		return result, nil
	}
	bad := errors.New("Invalid TELEGRAM_FILE_EXTENSIONS")
	for _, rule := range strings.Split(raw, ";") {
		name, list, ok := strings.Cut(rule, ":")
		if !ok || name == "" {
			return nil, bad
		}
		for _, ext := range strings.Split(strings.ToLower(list), ",") {
			ext = strings.TrimSpace(ext)
			if !strings.HasPrefix(ext, ".") || len(ext) < 2 {
				return nil, bad
			}
			result[name] = append(result[name], ext)
		}
	}
	return result, nil
}
