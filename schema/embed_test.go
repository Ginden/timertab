package schema

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestEmbeddedSchemaIDMatchesV1URL(t *testing.T) {
	var doc struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal(V1JSON, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ID != V1URL {
		t.Fatalf("$id = %q, want %q", doc.ID, V1URL)
	}
}

// TestV1TagPublishesEmbeddedSchema reads schema/v1.json from the V1Tag release
// and requires it to match the embedded schema apart from descriptions, so a
// generated $schema reference accepts everything timertab writes.
func TestV1TagPublishesEmbeddedSchema(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}
	tagged, err := exec.Command("git", "show", V1Tag+":schema/v1.json").Output()
	if err != nil {
		tags, tagErr := exec.Command("git", "tag", "--list", "v*").Output()
		if tagErr != nil || len(strings.Fields(string(tags))) == 0 {
			t.Skip("no release tags available (shallow clone?)")
		}
		for _, tag := range strings.Fields(string(tags)) {
			if compareReleaseTags(tag, V1Tag) >= 0 {
				t.Fatalf("V1Tag %s is not tagged but %s exists; point V1Tag at a published release", V1Tag, tag)
			}
		}
		t.Skipf("V1Tag %s is newer than every tag; it is verified once that release is tagged", V1Tag)
	}

	if got, want := structural(t, tagged), structural(t, V1JSON); !reflect.DeepEqual(got, want) {
		t.Fatalf("schema/v1.json at %s differs structurally from the embedded schema; set V1Tag to the upcoming release", V1Tag)
	}
}

func structural(t *testing.T, raw []byte) any {
	t.Helper()
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return stripAnnotations(doc)
}

func stripAnnotations(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			if key == "description" || key == "$id" {
				continue
			}
			out[key] = stripAnnotations(child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = stripAnnotations(child)
		}
		return out
	default:
		return value
	}
}

// compareReleaseTags orders vMAJOR.MINOR.PATCH tags numerically; any
// pre-release suffix is ignored.
func compareReleaseTags(a, b string) int {
	pa, pb := releaseParts(a), releaseParts(b)
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func releaseParts(tag string) [3]int {
	var parts [3]int
	core, _, _ := strings.Cut(strings.TrimPrefix(tag, "v"), "-")
	for i, field := range strings.SplitN(core, ".", 3) {
		parts[i], _ = strconv.Atoi(field)
	}
	return parts
}
