// Package protocol embeds the shared arena files. Everything else in this folder comes from the
// client repo through make protocol-sync.
package protocol

import "embed"

// Maps holds protocol/maps/<arena>.json, the battlefields both servers and the client share.
//
//go:embed maps/*.json
var Maps embed.FS

// Tags is protocol/tags.json, the words troop tags are made of.
//
//go:embed tags.json
var Tags []byte
