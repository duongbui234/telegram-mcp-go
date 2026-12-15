package app

import (
	"math"
	"strings"

	"github.com/duongbui234/telegram-mcp-go/internal/gate"
)

// tool is everything the server needs to know about one MCP tool. Cross-cutting
// code (schema, validation, the gate, account fan-out, transport checks) reads
// these fields; it never compares tool names.
type tool struct {
	name, description  string
	read, destructive  bool   // MCP annotations; read also decides read-only exposure
	required, optional string // argument names, space separated
	run                func(*request) (any, error)

	target  func(*request) (scalar, error) // the chat the gate opens; nil means chat_id
	access  gate.Access                    // how the target is used
	ungated bool                           // the handler opens every chat itself

	localOnly  bool // only over the local HTTP connection, for one named account
	explicit   bool // needs an account even with several configured
	roster     bool // reports every account itself, one line each
	usesEvents bool // needs the incoming event log

	limit, pageSize, seconds int    // largest accepted values
	int32MaxID               bool   // max_id is a message ID, not a user ID
	manyIDs                  bool   // accepts more than 100 message_ids
	listArg                  string // argument that also accepts a list
	textIDs                  bool   // message_id is advertised as integer or string
	schemaAs                 map[string]string
}

type option func(*tool)

// spec declares a tool. Read tools open their chat for reading, others for
// writing; options refine that and the argument limits.
func spec(name, description string, read, destructive bool, required, optional string, run func(*request) (any, error), opts ...option) tool {
	t := tool{name: name, description: description, read: read, destructive: destructive, required: required, optional: optional, run: run,
		limit: 100, pageSize: 100, seconds: 30}
	if !read {
		t.access = gate.Write
	}
	for _, o := range opts {
		o(&t)
	}
	return t
}

// on names the argument holding the chat.
func on(field func(*request) scalar) option {
	return func(t *tool) { t.target = func(r *request) (scalar, error) { return field(r), nil } }
}

// onUsername opens @username taken from field.
func onUsername(field func(*request) string) option {
	return on(func(r *request) scalar { return scalar("@" + strings.TrimPrefix(field(r), "@")) })
}

func resolving(f func(*request) (scalar, error)) option { return func(t *tool) { t.target = f } }

// as overrides how the chat is used.
func as(a gate.Access) option { return func(t *tool) { t.access = a } }

func maxLimit(n int) option    { return func(t *tool) { t.limit = n } }
func maxPageSize(n int) option { return func(t *tool) { t.pageSize = n } }
func maxSeconds(n int) option  { return func(t *tool) { t.seconds = n } }

// batch lets argument (chat_id, message_id or file_path) also take a list.
func batch(argument string) option { return func(t *tool) { t.listArg = argument } }

// schemaFrom advertises argument with the schema of input field.
func schemaFrom(argument, field string) option {
	return func(t *tool) { t.schemaAs = map[string]string{argument: field} }
}

var (
	ungated      option = func(t *tool) { t.ungated = true }
	localOnly    option = func(t *tool) { t.localOnly = true }
	explicit     option = func(t *tool) { t.explicit = true }
	roster       option = func(t *tool) { t.roster = true }
	needsEvents  option = func(t *tool) { t.usesEvents = true }
	manyIDs      option = func(t *tool) { t.manyIDs = true }
	textIDs      option = func(t *tool) { t.textIDs = true }
	unbounded    option = maxLimit(math.MaxInt32)
	messageMaxID option = func(t *tool) { t.int32MaxID = true }
)

// Common chat arguments.
var (
	byGroup   = on(func(r *request) scalar { return r.GroupID })
	byContact = on(func(r *request) scalar { return r.ContactID })
	byUser    = on(func(r *request) scalar { return r.UserID })
	byChannel = on(func(r *request) scalar { return r.Channel })
	toChat    = on(func(r *request) scalar { return r.ToChatID })
	byBot     = onUsername(func(r *request) string { return r.BotUsername })
)
