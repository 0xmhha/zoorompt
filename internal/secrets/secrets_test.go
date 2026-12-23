package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/osx"
)

func TestSecretValueNeverLeaksInFmtOrJSON(t *testing.T) {
	raw := "synthetic-secret-token-never-print-me"
	v := NewValue([]byte(raw))

	for _, formatted := range []string{
		fmt.Sprintf("%s", v),
		fmt.Sprintf("%v", v),
		fmt.Sprintf("%+v", v),
		fmt.Sprintf("%#v", v),
	} {
		if strings.Contains(formatted, raw) {
			t.Fatalf("secret leaked in fmt output: %q", formatted)
		}
		if formatted != "[REDACTED]" {
			t.Fatalf("expected [REDACTED], got %q", formatted)
		}
	}

	b, err := json.Marshal(struct {
		Token Value `json:"token"`
	}{Token: v})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), raw) {
		t.Fatalf("secret leaked in JSON: %s", b)
	}
	if string(b) != `{"token":"[REDACTED]"}` {
		t.Fatalf("unexpected JSON output: %s", b)
	}
}

func TestStoreRoundTripStatusAndRedact(t *testing.T) {
	ctx := context.Background()
	st := NewStore(NewMemoryKeychain(), "zoorompt-test")

	secretText := "sk-ant-synthetic-test-key-0001"
	if err := st.Set(ctx, AnthropicAPIKey, NewValue([]byte(secretText))); err != nil {
		t.Fatalf("Set: %v", err)
	}

	got, err := st.Get(ctx, AnthropicAPIKey)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.RevealString() != secretText {
		t.Fatalf("round-trip mismatch")
	}

	status, err := st.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status[AnthropicAPIKey] || status[OpenAIAPIKey] {
		t.Fatalf("unexpected status map: %+v", status)
	}

	redacted := RedactText("header x-api-key="+secretText+" ok", []Value{got})
	if strings.Contains(redacted, secretText) {
		t.Fatalf("RedactText failed to scrub secret: %s", redacted)
	}

	if err := st.Delete(ctx, AnthropicAPIKey); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Get(ctx, AnthropicAPIKey); !errors.Is(err, osx.ErrSecretNotFound) {
		t.Fatalf("expected ErrSecretNotFound after delete, got %v", err)
	}
}
