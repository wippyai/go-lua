package typ

// alternativeSet groups types by hash and verifies equality within each
// bucket so collisions cannot drop distinct alternatives.
type alternativeSet map[uint64][]Type

func (s alternativeSet) contains(t Type) bool {
	for _, existing := range s[t.Hash()] {
		if SameAlternative(existing, t) {
			return true
		}
	}
	return false
}

func deduplicateTypes(types []Type) []Type {
	return uniqueMembers(types, false)
}

func uniqueMembers(types []Type, union bool) []Type {
	if len(types) == 0 {
		return nil
	}

	seen := make(alternativeSet)
	for _, t := range types {
		if !seen.contains(t) {
			h := t.Hash()
			seen[h] = append(seen[h], t)
		}
	}

	result := make([]Type, 0, len(types))
	for _, bucket := range seen {
		for _, t := range bucket {
			if union && seen.absorbs(t) {
				continue
			}
			result = append(result, t)
		}
	}
	return result
}

// A | (A & B) = A. Retaining the redundant intersection can feed a
// larger union into the next narrowing on every pass through a loop.
func (s alternativeSet) absorbs(t Type) bool {
	if inter, ok := t.(*Intersection); ok {
		for _, part := range inter.Members {
			if s.contains(part) {
				return true
			}
		}
	}
	return false
}
