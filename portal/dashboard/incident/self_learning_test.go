package incident

import (
	"testing"
)

func TestAutoIngestVerifiedPostMortem_NilDBBlocked(t *testing.T) {
	res := AutoIngestVerifiedPostMortem(nil, nil, 123, "admin", "service RUNNING")
	if res.Ingested {
		t.Fatalf("expected Ingested=false when db is nil")
	}
	if res.Rule6Verified {
		t.Fatalf("expected Rule6Verified=false when db is nil")
	}
}

func TestSanitizePgArrayTag(t *testing.T) {
	got := sanitizePgArrayTag("LINUX-it-mkt NUC/01!")
	if got != "LINUX-IT-MKT_NUC_01_" {
		t.Fatalf("unexpected sanitized tag: %q", got)
	}
	if sanitizePgArrayTag("   ") != "GENERAL" {
		t.Fatalf("empty tag must default to GENERAL")
	}
}
