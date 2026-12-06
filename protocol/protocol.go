// Package protocol embeds the shared arena files. Everything else in this folder comes from the
// client repo through make protocol-sync.
package protocol

import _ "embed"

// Map is protocol/map.json, the arena both servers and the client share.
//
//go:embed map.json
var Map []byte
