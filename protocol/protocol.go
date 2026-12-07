// Package protocol embeds the shared arena files. Everything else in this folder comes from the
// client repo through make protocol-sync.
package protocol

import _ "embed"

// Map is protocol/map.json, the arena both servers and the client share.
//
//go:embed map.json
var Map []byte

// Tags is protocol/tags.json, the words troop tags are made of.
//
//go:embed tags.json
var Tags []byte
