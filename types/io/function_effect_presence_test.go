package io

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/wippyai/go-lua/types/constraint"
	"github.com/wippyai/go-lua/types/contract"
	"github.com/wippyai/go-lua/types/effect"
	"github.com/wippyai/go-lua/types/typ"
)

// These standalone function types have no parameters, return types or contract.
// V14 bytes were captured from the v14 writer. V13 has no framing.
func TestFunctionEffectWireVersions(t *testing.T) {
	const function = "0c00000000000000000000000000"
	for _, tc := range []struct {
		name   string
		header string
		row    string
		want   typ.EffectInfo
	}{
		{"v13 ambiguous", "", "0000000000", nil},
		{"v14 ambiguous", "545950450e", "0000000000", nil},
		{"v14 unknown", "545950450e", "0000000001010000003f", effect.Unknown},
		{"v14 throws", "545950450e", "01000000050000007468726f7700", effect.Throws()},
		{"v15 unspecified", "545950450f", "00", nil},
		{"v15 pure", "545950450f", "010000000000", effect.Empty},
		{"v15 unknown", "545950450f", "010000000001010000003f", effect.Unknown},
		{"v15 throws", "545950450f", "0101000000050000007468726f7700", effect.Throws()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := hex.DecodeString(tc.header + function + tc.row + "0000")
			if err != nil {
				t.Fatal(err)
			}
			got, err := Decode(wire)
			if err != nil {
				t.Fatal(err)
			}
			e := got.(*typ.Function).Effects
			if tc.want == nil {
				if e != nil {
					t.Fatalf("unexpected declared effects: %v", e)
				}
			} else if e == nil || !tc.want.Equals(e) {
				t.Fatalf("effects = %v, want %v", e, tc.want)
			}
			if tc.header == "545950450e" {
				encoded, err := Encode(got)
				if err != nil || !bytes.Equal(encoded, wire) {
					t.Fatalf("v14 re-encode = %x, %v; want %x", encoded, err, wire)
				}
			}
		})
	}
}

func TestInvalidFunctionEffects(t *testing.T) {
	for _, raw := range [][]byte{
		{1, 1, 0, 0, 0, 1, 0, 0, 0, 120, 0}, // unregistered label "x"
		{2},                                 // invalid declaration marker
		{1, 0, 0, 0, 0, 2},                  // invalid tail marker
		{1, 1, 0, 0, 0, 0, 0, 0, 0, 0},      // one label with no key
	} {
		r := typeReader{r: bytes.NewReader(raw), version: functionEffectPresenceVersion}
		_ = r.readFunctionEffects()
		if !errors.Is(r.err, ErrCorruptedData) {
			t.Fatalf("decoding %x: %v", raw, r.err)
		}
	}
}

func TestContractMutationTransformWireVersions(t *testing.T) {
	const function = "0c00000000000000000000000000"
	const contractPrefix = "01" + // contract present
		"010000000000000001000000000000000000000000000000" + // conditions and expression constraints
		"02000000060000006d757461746500000000" // two effects, first mutates parameter 0
	const contractSuffix = "0201000000" + // add one to the length
		"050000007468726f77" + // second effect throws
		"00000000000000" // closed row, no callbacks, return spec, or refinement
	for _, tc := range []struct {
		name      string
		header    string
		row       string
		transform string
		want      effect.TypeTransform
	}{
		{"v13 reserved tag", "", "0000000000", "03", effect.Unchanged{}},
		{"v14 reserved tag", "545950450e", "0000000000", "03", effect.Unchanged{}},
		{"v14 unknown tag", "545950450e", "0000000000", "63", effect.Unchanged{}},
		{"v15 unknown tag", "545950450f", "00", "63", nil},
		{"v15 container union", "545950450f", "00", "0302000000ffffffff", effect.ContainerElementUnion{
			Container: effect.ParamRef{Index: 2}, Value: effect.ParamRef{Index: -1},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := hex.DecodeString(tc.header + function + tc.row + contractPrefix + tc.transform + contractSuffix)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Decode(wire)
			if tc.want == nil {
				if err == nil || !strings.Contains(err.Error(), "unknown transform tag") {
					t.Fatalf("expected unknown transform tag error, got %v, %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := effect.Row{Labels: []effect.Label{
				effect.Mutate{Target: effect.ParamRef{Index: 0}, Transform: tc.want, LengthDelta: constraint.Const{Value: 1}},
				effect.Throw{},
			}}
			spec := contract.ExtractSpec(got)
			if spec == nil || !want.Equals(spec.Effects) {
				t.Fatalf("contract = %v, want effects %v", spec, want)
			}
		})
	}
}

func TestManifestFunctionEffectWireVersions(t *testing.T) {
	for _, tc := range []struct {
		name         string
		wire         string
		pureDeclared bool
	}{
		{"v14",
			"494e414d0e000000000000000006000000706f696e747300010f020000000400" +
				"0000707572650c00000000000000000000000000000000000000000000000a00" +
				"0000756e6465636c617265640c00000000000000000000000000000000000000" +
				"0000000000000000000100000005000000506f696e740f010000000100000078" +
				"0200000000000000000000000000000000000000000000000000000000", false},
		{"v15",
			"494e414d0f000000000000000006000000706f696e747300010f020000000400" +
				"0000707572650c0000000000000000000000000001000000000000000000000a" +
				"000000756e6465636c617265640c000000000000000000000000000000000000" +
				"0000000000000100000005000000506f696e740f010000000100000078020000" +
				"0000000000000000000000000000000000000000000000000000", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := hex.DecodeString(tc.wire)
			if err != nil {
				t.Fatal(err)
			}
			m, err := DecodeManifest(wire)
			if err != nil {
				t.Fatal(err)
			}
			r := m.Export.(*typ.Record)
			if e := r.GetField("undeclared").Type.(*typ.Function).Effects; e != nil {
				t.Fatalf("undeclared effects: %v", e)
			}
			e := r.GetField("pure").Type.(*typ.Function).Effects
			if (e != nil) != tc.pureDeclared || (e != nil && !effect.Empty.Equals(e)) {
				t.Fatalf("pure effects: %v", e)
			}
			if tc.name == "v14" {
				encoded, err := m.Encode()
				if err != nil || !bytes.Equal(encoded, wire) {
					t.Fatalf("v14 manifest re-encode = %x, %v; want %x", encoded, err, wire)
				}
			}
		})
	}
}
