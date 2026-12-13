package typ

import "github.com/wippyai/go-lua/internal"

// EffectInfo describes function effects (e.g., io, throw).
// Implemented by effect.Row.
type EffectInfo interface {
	internal.Equaler
	IsEffectInfo()
}

// SpecInfo describes function specifications (pre/post conditions).
// Implemented by *contract.Spec.
//
// To compare distinct specs for SameAlternative, implementations can provide
// CompareAlternative(SpecInfo) (bool, [][2]Type). It compares metadata
// symmetrically with another spec of the same concrete type and reports any
// nested type pairs that still require comparison.
type SpecInfo interface {
	internal.Equaler
	IsSpecInfo()
}

// RefinementInfo describes type refinements from function calls.
// Implemented by *constraint.FunctionRefinement.
type RefinementInfo interface {
	internal.Equaler
	IsRefinementInfo()
}
