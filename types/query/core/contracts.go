package core

import (
	"github.com/wippyai/go-lua/types/subtype"
	"github.com/wippyai/go-lua/types/typ"
	"github.com/wippyai/go-lua/types/typ/unwrap"
)

// PreserveFunctionContracts retains proved behavior when a known value is
// viewed through a compatible signature. Unknown values supply no guarantees.
func PreserveFunctionContracts(view, actual typ.Type) typ.Type {
	return preserveFunctionContracts(view, actual, 0)
}

func preserveFunctionContracts(view, actual typ.Type, depth int) typ.Type {
	if view == nil || actual == nil || depth >= typ.DefaultRecursionDepth {
		return view
	}
	switch target := unwrap.Alias(view).(type) {
	case *typ.Function:
		if projected := functionContractView(target, actual, depth+1); projected != target && subtype.IsSubtype(actual, target) {
			return projected
		}
	case *typ.Record:
		result := target
		for _, field := range target.Fields {
			source, ok := Field(actual, field.Name)
			if !ok {
				continue
			}
			enriched := preserveFunctionContracts(field.Type, source, depth+1)
			if enriched != field.Type {
				field.Type = enriched
				result = result.WithField(field)
			}
		}
		if result != target {
			return result
		}
	}
	return view
}

// Each possible callee retains its own contract on the declared signature.
// Calling the union applies a guarantee only when every alternative declares it.
func functionContractView(target *typ.Function, actual typ.Type, depth int) typ.Type {
	if depth >= typ.DefaultRecursionDepth {
		return target
	}
	var members []typ.Type
	switch source := unwrap.Alias(actual).(type) {
	case *typ.Function:
		if source.Spec != nil {
			return target.WithSpec(source.Spec)
		}
		return target
	case *typ.Intersection:
		members = source.Members
	case *typ.Union:
		members = source.Members
	default:
		return target
	}
	projected := make([]typ.Type, 0, len(members))
	for _, member := range members {
		projected = append(projected, functionContractView(target, member, depth+1))
	}
	if len(projected) == 0 {
		return target
	}
	return typ.NewUnion(projected...)
}
