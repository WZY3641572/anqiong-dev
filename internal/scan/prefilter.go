package scan

import (
	resyntax "regexp/syntax"
	"strings"
	"unicode"
)

// fpPrefilter is a sound necessary condition for a regexp match: if a target
// matches the original regexp, it must contain at least one of anyOf.
// anyOf literals are stored lower-case because every comparison lower-cases the
// target too; that is conservative for case-sensitive patterns (it may keep a
// candidate that the regexp then rejects, but can never skip a real match).
type fpPrefilter struct {
	anyOf []string
	ids   []int32
}

func (p *fpPrefilter) strength() int {
	if p == nil || len(p.anyOf) == 0 {
		return -1
	}
	min := len(p.anyOf[0])
	for _, lit := range p.anyOf[1:] {
		if len(lit) < min {
			min = len(lit)
		}
	}
	return min
}

func (p *fpPrefilter) matches(body, lowerBody string) bool {
	_ = body
	for _, lit := range p.anyOf {
		if strings.Contains(lowerBody, lit) {
			return true
		}
	}
	return false
}

// requiredLiteral derives a sound necessary condition from the regexp syntax
// tree. Only literals whose runes are ASCII are used so strings.ToLower is a
// safe normalisation on every platform.
func requiredLiteral(re *resyntax.Regexp) *fpPrefilter {
	if re == nil {
		return nil
	}
	switch re.Op {
	case resyntax.OpLiteral:
		if len(re.Rune) == 0 {
			return nil
		}
		for _, r := range re.Rune {
			if r > unicode.MaxASCII {
				return nil
			}
		}
		return &fpPrefilter{anyOf: []string{strings.ToLower(string(re.Rune))}}
	case resyntax.OpCapture, resyntax.OpPlus:
		if len(re.Sub) == 0 {
			return nil
		}
		return requiredLiteral(re.Sub[0])
	case resyntax.OpRepeat:
		if re.Min < 1 || len(re.Sub) == 0 {
			return nil
		}
		return requiredLiteral(re.Sub[0])
	case resyntax.OpConcat:
		var best *fpPrefilter
		for _, sub := range re.Sub {
			c := requiredLiteral(sub)
			if c != nil && c.strength() > best.strength() {
				best = c
			}
		}
		return best
	case resyntax.OpAlternate:
		merged := &fpPrefilter{}
		for _, sub := range re.Sub {
			c := requiredLiteral(sub)
			if c == nil {
				return nil
			}
			merged.anyOf = append(merged.anyOf, c.anyOf...)
		}
		if len(merged.anyOf) == 0 {
			return nil
		}
		return merged
	default:
		return nil
	}
}

func buildPrefilter(pattern string) *fpPrefilter {
	re, err := resyntax.Parse(pattern, resyntax.Perl)
	if err != nil {
		return nil
	}
	return requiredLiteral(re)
}

// prefilterAutomaton is a compact Aho-Corasick matcher over all body-rule
// required literals. One pass over a response body replaces one strings.Contains
// scan per rule (and avoids running 30+ regexp engines on large HTML pages).
type prefilterAutomaton struct {
	nodes [][256]int32
	fail  []int32
	out   [][]int32
	count int
}

func buildPrefilterAutomaton(needles []string) *prefilterAutomaton {
	if len(needles) == 0 {
		return &prefilterAutomaton{}
	}
	ac := &prefilterAutomaton{count: len(needles)}
	ac.nodes = append(ac.nodes, [256]int32{})
	ac.fail = append(ac.fail, 0)
	ac.out = append(ac.out, nil)
	// Insert each lower-case ASCII literal into a fresh trie node chain.
	for id, needle := range needles {
		cur := int32(0)
		for i := 0; i < len(needle); i++ {
			b := needle[i]
			nxt := ac.nodes[cur][b]
			if nxt == 0 {
				nxt = int32(len(ac.nodes))
				ac.nodes[cur][b] = nxt
				ac.nodes = append(ac.nodes, [256]int32{})
				ac.fail = append(ac.fail, 0)
				ac.out = append(ac.out, nil)
			}
			cur = nxt
		}
		ac.out[cur] = append(ac.out[cur], int32(id))
	}
	// BFS failure links; complete the transition table so scanning is O(n).
	queue := make([]int32, 0, len(ac.nodes))
	for b := 0; b < 256; b++ {
		if child := ac.nodes[0][b]; child != 0 {
			ac.fail[child] = 0
			queue = append(queue, child)
		}
	}
	for head := 0; head < len(queue); head++ {
		r := queue[head]
		for b := 0; b < 256; b++ {
			child := ac.nodes[r][b]
			if child == 0 {
				ac.nodes[r][b] = ac.nodes[ac.fail[r]][b]
				continue
			}
			ac.fail[child] = ac.nodes[ac.fail[r]][b]
			if outs := ac.out[ac.fail[child]]; len(outs) > 0 {
				ac.out[child] = append(ac.out[child], outs...)
			}
			queue = append(queue, child)
		}
	}
	return ac
}

// scan folds ASCII upper-case bytes on the fly while walking the automaton.
// Every needle is lower-case ASCII, so this avoids allocating a lower-cased
// copy of the response body and is still a sound necessary condition for both
// case-sensitive and case-insensitive regexps.
func (ac *prefilterAutomaton) scan(body string, hits []bool) {
	if ac == nil || len(ac.nodes) == 0 {
		return
	}
	state := int32(0)
	for i := 0; i < len(body); i++ {
		b := body[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		state = ac.nodes[state][b]
		for _, id := range ac.out[state] {
			if int(id) < len(hits) {
				hits[id] = true
			}
		}
	}
}

// attachBodyPrefilters assigns global needle IDs to body matchers and builds
// one shared automaton for each DetectFingerprints call.
func attachBodyPrefilters(rules []compiledFingerprint) *prefilterAutomaton {
	needleIDs := map[string]int32{}
	var needles []string
	for i := range rules {
		for j := range rules[i].matchers {
			m := &rules[i].matchers[j]
			if m.kind != fpKindBody || m.prefilter == nil {
				continue
			}
			ids := make([]int32, 0, len(m.prefilter.anyOf))
			for _, lit := range m.prefilter.anyOf {
				if lit == "" {
					continue
				}
				id, ok := needleIDs[lit]
				if !ok {
					id = int32(len(needles))
					needleIDs[lit] = id
					needles = append(needles, lit)
				}
				ids = append(ids, id)
			}
			if len(ids) == 0 {
				m.prefilter = nil
				continue
			}
			m.prefilter.ids = ids
		}
	}
	return buildPrefilterAutomaton(needles)
}
