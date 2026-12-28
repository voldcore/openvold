package identity

import (
	"net/http/httptest"
	"testing"
)

const officialTestSession = "ses_012345678fcdABCDEFGHIJKLMN"

func TestEpochRemintsOfficialSessionAndProject(t *testing.T) {
	previous := Epoch()
	identityEpoch.Store(0)
	t.Cleanup(func() { identityEpoch.Store(previous) })

	request := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	request.Header.Set("x-opencode-session", officialTestSession)
	request.Header.Set("x-opencode-session-id", officialTestSession)
	request.Header.Set("x-opencode-project", "project-abc")
	body := map[string]any{}

	base := DeriveRequestIDs(request, body, "scope")
	if base.Session != officialTestSession {
		t.Fatalf("epoch 0 session = %q, want official id verbatim", base.Session)
	}
	if base.ChildSession != officialTestSession {
		t.Fatalf("epoch 0 child session = %q, want official id verbatim", base.ChildSession)
	}
	if base.Project != "project-abc" {
		t.Fatalf("epoch 0 project = %q, want client project verbatim", base.Project)
	}

	if bumped := BumpEpoch(); bumped == 0 {
		t.Fatal("BumpEpoch returned 0")
	}

	after := DeriveRequestIDs(request, body, "scope")
	if after.Session == officialTestSession || after.Session == base.Session {
		t.Fatalf("post-rotation session = %q, want a fresh canonical id", after.Session)
	}
	if !canonicalSessionPattern.MatchString(after.Session) {
		t.Fatalf("post-rotation session %q does not match the canonical layout", after.Session)
	}
	if !descendingTimePartPattern.MatchString(after.Session[4:16]) {
		t.Fatalf("post-rotation session %q has an implausible time part", after.Session)
	}
	if after.ChildSession == officialTestSession {
		t.Fatalf("post-rotation child session = %q, want a fresh canonical id", after.ChildSession)
	}
	if after.Project == base.Project || len(after.Project) != 40 {
		t.Fatalf("post-rotation project = %q, want a fresh 40-char project id", after.Project)
	}

	stable := DeriveRequestIDs(request, body, "scope")
	if stable.Session != after.Session || stable.Project != after.Project {
		t.Fatalf("identity changed within one epoch: session %q -> %q, project %q -> %q", after.Session, stable.Session, after.Project, stable.Project)
	}

	BumpEpoch()
	next := DeriveRequestIDs(request, body, "scope")
	if next.Session == after.Session {
		t.Fatalf("session %q did not change after another epoch bump", next.Session)
	}
	if next.Project == after.Project {
		t.Fatalf("project %q did not change after another epoch bump", next.Project)
	}
}
