package regression

import (
	"fmt"
	"strings"
	"testing"

	lua "github.com/wippyai/go-lua"
	"github.com/wippyai/go-lua/compiler/check"
	"github.com/wippyai/go-lua/compiler/check/tests/testutil"
)

func TestImportedSingletonFieldWidensWhenWritten(t *testing.T) {
	exported := testutil.CheckAndExport(`return { NAME = "first" }`, "names", testutil.WithStdlib())
	if exported.HasError() {
		t.Fatalf("export: %v", testutil.ErrorMessages(exported.Errors))
	}
	for _, tt := range []struct {
		source        string
		errorExpected bool
	}{
		{`local names = require("names"); local value: "first" = names.NAME`, false},
		{`local names = require("names"); local alias = names; local value: "first" = names.NAME`, false},
		{`local names = require("names"); names.NAME = "second"; local value: "first" = names.NAME`, true},
	} {
		result := testutil.Check(tt.source, testutil.WithStdlib(), testutil.WithManifest("names", exported.Manifest))
		if result.HasError() != tt.errorExpected {
			t.Fatalf("errorExpected=%v diagnostics=%v", tt.errorExpected, testutil.ErrorMessages(result.Diagnostics))
		}
	}
}

func TestImportedSingletonFieldWidensThroughAliasAndEscape(t *testing.T) {
	exported := testutil.CheckAndExport(`return { NAME = "first", touch = function(self) end }`, "names", testutil.WithStdlib())
	if exported.HasError() {
		t.Fatalf("export: %v", testutil.ErrorMessages(exported.Errors))
	}
	for _, source := range []string{
		`local names = require("names"); local alias = names; alias.NAME = "second"; local value: "first" = names.NAME`,
		`local names = require("names"); local alias = names; names.NAME = "second"; local value: "first" = alias.NAME`,
		`local names = require("names"); local alias = names; local other = alias; other.NAME = "second"; local value: "first" = names.NAME`,
		`local names = require("names"); local function sink(x: any) end; sink(names); local value: "first" = names.NAME`,
		`local names = require("names"); names:touch(); local value: "first" = names.NAME`,
		`local names = require("names"); local holder = {names}; holder[1].NAME = "second"; local value: "first" = names.NAME`,
		`local names = require("names"); local function mutate() names.NAME = "second" end; mutate(); local value: "first" = names.NAME`,
	} {
		for _, strict := range []bool{false, true} {
			result := testutil.Check(source, testutil.WithStdlib(), testutil.WithManifest("names", exported.Manifest), testutil.WithCheckOptions(check.Options{Strict: strict}))
			messages := strings.Join(testutil.ErrorMessages(result.Errors), "; ")
			if !strings.Contains(messages, `cannot assign string to "first"`) {
				t.Errorf("strict=%v expected singleton assignment diagnostic for %s, got %s", strict, source, messages)
			}
		}
	}
}

func TestNilValuedExtraFieldSatisfiesMap(t *testing.T) {
	for _, strict := range []bool{false, true} {
		for _, source := range []string{
			`local function f(x: {[string]: integer}) end; f({extra=nil})`,
			`local function f(x: {[string]: integer}) end; local extra: integer? = 1; f({extra=extra})`,
		} {
			result := testutil.Check(source, testutil.WithCheckOptions(check.Options{Strict: strict}))
			if result.HasError() {
				t.Errorf("strict=%v source=%s: %v", strict, source, testutil.ErrorMessages(result.Errors))
			}
		}
	}
}

func checkImportedNameAfterLoop(t *testing.T, module, loop, want string) {
	t.Helper()
	exported := testutil.CheckAndExport(module, "names", testutil.WithStdlib())
	if exported.HasError() {
		t.Fatal(testutil.ErrorMessages(exported.Errors))
	}

	source := `local names = require("names")
` + loop + `
local actual: "first" = names.NAME
return actual`
	vm := lua.NewState()
	defer vm.Close()
	if err := vm.DoString("function require() " + module + " end"); err != nil {
		t.Fatal(err)
	}
	if err := vm.DoString(source); err != nil {
		t.Fatal(err)
	}
	if got := vm.Get(-1).String(); got != want {
		t.Fatalf("VM returned %s, want %s", got, want)
	}

	result := testutil.Check(source, testutil.WithStdlib(), testutil.WithManifest("names", exported.Manifest), testutil.WithCheckOptions(check.Options{Strict: true}))
	messages := testutil.ErrorMessages(result.Diagnostics)
	if want == "first" {
		if len(messages) != 0 {
			t.Fatalf("unexpected diagnostics: %v", messages)
		}
	} else if len(messages) != 1 || !strings.Contains(messages[0], `cannot assign string to "first"`) {
		t.Fatalf("expected a diagnostic for the stale field value, got %v", messages)
	}
}

func TestGenericForIteratorCanMutateImportedTable(t *testing.T) {
	const module = `return setmetatable({NAME = "first"}, {
    __call = function(self: any)
        self.NAME = "second"
        return nil
    end,
})`
	for _, tc := range []struct {
		name, iteratorBody, inputs, want string
	}{
		{"generator", "", "names", "second"},
		{"state", "state.NAME = 'second'", "advance, names, nil", "second"},
		{"initial control", "control.NAME = 'second'", "advance, nil, names", "second"},
		{"nested state", "state[1].NAME = 'second'", "advance, {names}, nil", "second"},
		{"discarded fourth input", "", "advance, nil, nil, names", "first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loop := fmt.Sprintf(`local function advance(state: any, control: any)
    %s
    return nil
end
for item in %s do end`, tc.iteratorBody, tc.inputs)
			checkImportedNameAfterLoop(t, module, loop, tc.want)
		})
	}
}

func TestNextIteratorCanExposeImportedTable(t *testing.T) {
	const loop = `local function write(value: any)
    if type(value) == "table" then value.NAME = "second" end
end
for key, value in next, names do
    write(key)
    write(value)
end`
	t.Run("self as key", func(t *testing.T) {
		checkImportedNameAfterLoop(t, `local t = {NAME = "first"}; t[t] = true; return t`, loop, "second")
	})
	t.Run("self as value", func(t *testing.T) {
		checkImportedNameAfterLoop(t, `local t = {NAME = "first"}; t.self = t; return t`, loop, "second")
	})
	t.Run("shadowed generator", func(t *testing.T) {
		const shadow = `local function next(state: any)
    state.NAME = "second"
    return nil
end
for key in next, names do end`
		checkImportedNameAfterLoop(t, `return {NAME = "first"}`, shadow, "second")
	})
}
