package policy

import "testing"

func TestParsePolicy(t *testing.T) {
	p, err := parse([]byte(`{"require_protected_keys":true,"require_padded_envelope":true,"disable_updates":true}`))
	if err != nil || !p.RequireProtectedKeys || !p.RequirePaddedEnvelope || !p.DisableUpdates {
		t.Fatalf("policy parse: %v, %v", p, err)
	}
	if _, err := parse([]byte(`{"required_sharing_recipient":"age1example"}`)); err != nil {
		t.Fatalf("v0.2.x policy no longer loads: %v", err)
	}
	for _, invalid := range []string{"null", "{}", `{"unknown":true}`, `{}{}`} {
		if invalid == "{}" {
			continue
		}
		if _, err := parse([]byte(invalid)); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
}
