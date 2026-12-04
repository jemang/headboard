package acl

import (
	"strings"
	"testing"
)

// QA finding 8: a comment on the last line with no final newline gave 422
// "the document does not parse"; the same text with a newline saved fine.
func TestTrailingLineCommentWithoutNewlineParses(t *testing.T) {
	doc, err := Parse("{\"acls\": []}\n// kept: the last line is a comment")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := doc.Text(); got != "{\"acls\": []}\n// kept: the last line is a comment\n" {
		t.Errorf("text = %q", got)
	}

	// a document that already parses is left byte for byte
	for _, s := range []string{"{\"acls\": []}", "{\"acls\": []}\n// c\n", "{} /* c */"} {
		d, err := Parse(s)
		if err != nil || d.Text() != s {
			t.Errorf("%q: %v %q", s, err, d.Text())
		}
	}

	// a real error still fails, with its line and column
	_, err = Parse("{\n  \"acls\": [,]\n}")
	if err == nil || !strings.Contains(err.Error(), "line 2") || !strings.Contains(err.Error(), "column") {
		t.Errorf("real error: %v", err)
	}
}
