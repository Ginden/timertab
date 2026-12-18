package schema

import _ "embed"

// V1Tag is the release whose schema/v1.json new configs reference. It must
// point at a tag whose schema accepts everything the embedded schema accepts;
// embed_test.go checks the tagged contents. When the schema changes
// structurally, set it to the upcoming release tag in the same change.
const V1Tag = "v1.4.1"

// V1URL is the $schema reference written into new configs and the $id of the
// embedded schema.
const V1URL = "https://raw.githubusercontent.com/ginden/timertab/" + V1Tag + "/schema/v1.json"

// V1JSON is the embedded v1 schema used for runtime validation in release binaries.
//
//go:embed v1.json
var V1JSON []byte
