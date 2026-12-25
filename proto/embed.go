package protoembed

import _ "embed"

// RetrieverJSON is the embedded protobufjs descriptor for Dota 2 GC messages.
//
//go:embed retriever.json
var RetrieverJSON []byte
