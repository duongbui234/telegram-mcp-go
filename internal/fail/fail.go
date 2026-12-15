// Package fail holds the errors every module shares. Only Public messages and
// the two sentinels below reach the MCP caller verbatim; anything else is
// reduced to a short code so internal details never leak.
package fail

import "errors"

// Denied reports a chat, path or action outside the configured policy.
var Denied = errors.New("access denied")

// Invalid reports malformed arguments or a message outside the target chat.
var Invalid = errors.New("invalid arguments")

// Public is an error whose text is safe and useful to show the caller.
type Public string

func (e Public) Error() string { return string(e) }
