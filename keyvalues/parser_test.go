package keyvalues

import "testing"

// TestParseAppInfo reads the public build from a product info buffer, with
// the escapes, comments, bare tokens, conditionals and NUL terminator that
// Steam's text may carry.
func TestParseAppInfo(t *testing.T) {
	// Decode a buffer shaped like Deadlock's product info.
	data := []byte(`"appinfo"
{
	"appid"		"1422450"
	"common"
	{
		"name"		"Deadlock \"beta\"\\test"
		// a comment
		"oslist"	"windows" [$WIN32]
	}
	depots
	{
		"branches"
		{
			"public"
			{
				"buildid"		"20876543"
				"timeupdated"		"1795928820"
			}
			"public"
			{
				"buildid"		"1"
			}
		}
	}
}
` + "\x00trailing")
	root, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}

	// Follow paths without case distinction; the first repeated key wins.
	info := root.Child("appinfo")
	if got := info.Lookup("depots", "branches", "public", "buildid").String(); got != "20876543" {
		t.Fatalf("buildid = %q", got)
	}
	if got := info.Lookup("common", "name").String(); got != `Deadlock "beta"\test` {
		t.Fatalf("name = %q", got)
	}
	if got := info.Lookup("Common", "OSList").String(); got != "windows" {
		t.Fatalf("oslist = %q", got)
	}
	if info.Lookup("depots", "missing", "buildid") != nil {
		t.Fatal("missing path returned a node")
	}
}

// TestParseRejectsMalformed refuses truncated and unbalanced documents.
func TestParseRejectsMalformed(t *testing.T) {
	for _, data := range []string{`"a" {`, `"a" "b" }`, `"a"`, `"a" "unterminated`} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("accepted %q", data)
		}
	}
}
