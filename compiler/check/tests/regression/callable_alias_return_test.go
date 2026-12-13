package regression

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	lua "github.com/wippyai/go-lua"
	"github.com/wippyai/go-lua/compiler/check"
	"github.com/wippyai/go-lua/compiler/check/tests/testutil"
)

func TestCallableAliasKeepsOptionalReturn(t *testing.T) {
	const program = `local function maybe(flag: boolean): number?
    if flag then return 1 end
    return nil
end
local f = maybe
local box = {call = f}
f = box.call
local value = f(false)
%s
local n: number = value
return n + 1`
	for _, tc := range []struct {
		name, guard string
		want        []string
	}{
		{"unchecked", "", []string{"cannot assign number? to number"}},
		{"nil guard", "if value == nil then return 0 end", nil},
		{"type guard", "if type(value) ~= 'number' then return 0 end", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := fmt.Sprintf(program, tc.guard)
			vm := lua.NewState()
			defer vm.Close()
			err := vm.DoString(source)
			if len(tc.want) == 0 {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "between nil and number") {
				t.Fatalf("expected arithmetic on nil, got %v", err)
			}
			result := testutil.Check(source, testutil.WithStdlib(), testutil.WithCheckOptions(check.Options{Strict: true}))
			if got := testutil.ErrorMessages(result.Diagnostics); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCallableAliasKeepsIndependentAssignment(t *testing.T) {
	const program = `local function choose(flag: boolean)
    local f = function(): number return 1 end
    local box = {call = f}
    f = box.call
    if flag then f = function(): string return "hello" end end
    local value = f()
    %s
    local n: number = value
    return n + 1
end
return choose(true)`
	for _, tc := range []struct {
		name, guard string
		valid       bool
	}{
		{"both sources", "", false},
		{"narrowed source", "if type(value) ~= 'number' then return 0 end", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := testutil.Check(fmt.Sprintf(program, tc.guard), testutil.WithStdlib(), testutil.WithCheckOptions(check.Options{Strict: true}))
			errors := testutil.ErrorMessages(result.Diagnostics)
			if tc.valid && len(errors) > 0 || !tc.valid && (len(errors) != 1 || !strings.Contains(errors[0], "string") || !strings.Contains(errors[0], "to number")) {
				t.Fatalf("valid=%v, got %v", tc.valid, errors)
			}
		})
	}
}

func TestLoopRecomputesOffsetWithoutLosingIntegerEvidence(t *testing.T) {
	const source = `local function advance(bytes: string)
    local offset = 0
    while offset < #bytes do
        local ending = math.min(#bytes, offset + 2)
        offset = ending
    end
    return offset
end
return advance("abcde")`
	result := testutil.Check(source, testutil.WithStdlib(), testutil.WithCheckOptions(check.Options{Strict: true}))
	if len(result.Diagnostics) != 0 {
		t.Fatalf("offset loop failed strict checking: %v", result.Diagnostics)
	}
}
