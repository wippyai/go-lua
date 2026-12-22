package errors

import (
	"testing"

	"github.com/wippyai/go-lua/compiler/check/tests/testutil"
	"github.com/wippyai/go-lua/types/diag"
)

func TestErrorFormatTypeDeclaration(t *testing.T) {
	t.Run("valid_format_call", func(t *testing.T) {
		source := `
local base = errors.new({message = "record missing", kind = errors.NOT_FOUND})
local inner = errors.wrap(base, "load user")
local outer = errors.wrap(inner, "handle request")
local full: string = outer:format()
local plain: string = base:format()
local _ = full .. plain
`
		result := testutil.Check(source, testutil.WithStdlib())
		if result.HasError() {
			for _, d := range result.Diagnostics {
				if d.Severity == diag.SeverityError {
					t.Logf("error at line %d: %s", d.Position.Line, d.Message)
				}
			}
			t.Fatal("expected valid err:format() usage to type-check")
		}
	})

	t.Run("rejects_wrong_assignment", func(t *testing.T) {
		source := `
local err: Error = errors.new({message = "boom", kind = errors.INTERNAL})
local full: number = err:format()
local _ = full
`
		result := testutil.Check(source, testutil.WithStdlib())
		if !result.HasError() {
			t.Fatal("expected assigning err:format() to number to fail type-checking")
		}
	})
}
