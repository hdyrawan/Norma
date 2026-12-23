package tool

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestEnvRead_ExistingKey(t *testing.T) {
	os.Setenv("NORMA_TEST_ENV_KEY", "testvalue")
	defer os.Unsetenv("NORMA_TEST_ENV_KEY")

	tool := NewEnvRead()
	input, _ := json.Marshal(map[string]any{"keys": []string{"NORMA_TEST_ENV_KEY"}})
	res, err := tool.Call(context.Background(), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if out["NORMA_TEST_ENV_KEY"] != "testvalue" {
		t.Errorf("expected testvalue, got %v", out["NORMA_TEST_ENV_KEY"])
	}
}

func TestEnvRead_MissingKey(t *testing.T) {
	os.Unsetenv("NORMA_NO_SUCH_VAR_XYZ")
	tool := NewEnvRead()
	input, _ := json.Marshal(map[string]any{"keys": []string{"NORMA_NO_SUCH_VAR_XYZ"}})
	res, _ := tool.Call(context.Background(), input, nil)
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if v, ok := out["NORMA_NO_SUCH_VAR_XYZ"]; !ok || v != nil {
		t.Errorf("expected null for missing var, got %v", v)
	}
}

func TestEnvRead_MultipleKeys(t *testing.T) {
	os.Setenv("NORMA_A", "1")
	os.Setenv("NORMA_B", "2")
	os.Unsetenv("NORMA_C")
	defer func() {
		os.Unsetenv("NORMA_A")
		os.Unsetenv("NORMA_B")
	}()

	tool := NewEnvRead()
	input, _ := json.Marshal(map[string]any{"keys": []string{"NORMA_A", "NORMA_B", "NORMA_C"}})
	res, _ := tool.Call(context.Background(), input, nil)
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if out["NORMA_A"] != "1" || out["NORMA_B"] != "2" {
		t.Errorf("unexpected values: %v", out)
	}
	if out["NORMA_C"] != nil {
		t.Errorf("expected null for NORMA_C, got %v", out["NORMA_C"])
	}
}

func TestEnvRead_EmptyKeys(t *testing.T) {
	tool := NewEnvRead()
	input, _ := json.Marshal(map[string]any{"keys": []string{}})
	res, _ := tool.Call(context.Background(), input, nil)
	if res.IsError {
		t.Fatal(res.Flatten())
	}
	var out map[string]any
	json.Unmarshal([]byte(res.Flatten()), &out)
	if len(out) != 0 {
		t.Errorf("expected empty object, got %v", out)
	}
}
