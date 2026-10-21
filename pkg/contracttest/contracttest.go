// Package contracttest checks event payloads against the JSON Schemas in
// /contracts/events. Producers call it from their unit tests, so a payload
// change that breaks the published contract fails in the producing service's
// CI, before any consumer sees it.
package contracttest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/itsnjstyle27/squirtle/pkg/events"
)

// Dir finds contracts/events by walking up from the working directory.
func Dir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, "contracts", "events")
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("contracts/events not found above the working directory")
		}
		dir = parent
	}
}

// ValidateEvent wraps payload in an envelope exactly as a producer would and
// validates both the envelope and the payload against their schemas.
func ValidateEvent(t testing.TB, eventType string, version int, payload any) {
	t.Helper()
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	env, err := events.New(context.Background(), eventType, version, payload)
	if err != nil {
		t.Fatalf("build envelope: %v", err)
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := validate(filepath.Join(dir, "envelope.v1.schema.json"), raw); err != nil {
		t.Errorf("envelope violates contract: %v", err)
	}
	schema := filepath.Join(dir, fmt.Sprintf("%s.v%d.schema.json", eventType, version))
	if err := validate(schema, env.Payload); err != nil {
		t.Errorf("%s v%d payload violates %s:\n%v\npayload: %s", eventType, version, filepath.Base(schema), err, env.Payload)
	}
}

func validate(schemaPath string, doc []byte) error {
	c := jsonschema.NewCompiler()
	c.AssertFormat() // check "uuid", "date-time" etc., not just types
	sch, err := c.Compile(schemaPath)
	if err != nil {
		return fmt.Errorf("compile %s: %w", schemaPath, err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return err
	}
	return sch.Validate(inst)
}
