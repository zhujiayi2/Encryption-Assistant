package policy

import "testing"

func TestParsePolicy(t *testing.T) {
	p, err := parse([]byte(`{"disable_updates":true}`))
	if err != nil || !p.DisableUpdates {
		t.Fatalf("policy parse: %v, %v", p, err)
	}
	for _, invalid := range []string{"null", `{"required_sharing_recipient":"age1example"}`, `{"require_protected_keys":true}`, `{"require_padded_envelope":true}`, `{"unknown":true}`, `{}{}`} {
		if _, err := parse([]byte(invalid)); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
}
