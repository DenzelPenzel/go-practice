// Detect whether words of a message appear in a dictionary of banned words,
// with a trie as the expected structure.
//
// A related prompt asks to check whether one word contains another.
// Natural extensions: masking matches, case folding, many patterns at once
// (Aho-Corasick), evasion through spacing, leetspeak or look-alike Unicode.
package main

import (
	"strings"
	"unicode"
)

type trieNode struct {
	children map[rune]*trieNode
	done     bool
}

type Detector struct {
	root trieNode
}

func NewDetector(words []string) *Detector {
	d := &Detector{}
	for _, word := range words {
		tokens := tokenize(word)
		if len(tokens) == 0 {
			continue
		}
		node := &d.root
		for _, r := range strings.Join(tokens, string(' ')) {
			if node.children == nil {
				node.children = make(map[rune]*trieNode)
			}
			if _, ok := node.children[r]; !ok {
				node.children[r] = &trieNode{}
			}
			node = node.children[r]
		}
		node.done = true
	}
	return d
}

func (d *Detector) Contains(word string) bool {
	words := tokenize(word)
	for i := range words {
		if d.match(words[i:]) {
			return true
		}
	}

	return false
}

func (d *Detector) match(words []string) bool {
	node := &d.root
	for i, word := range words {
		// handle separator ' '
		if i > 0 {
			if node = node.children[' ']; node == nil {
				return false
			}
		}
		for _, w := range word {
			if node = node.children[w]; node == nil {
				return false
			}
		}
		if node.done {
			return true
		}
	}
	return false
}

func tokenize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !isRune(r)
	})
}

func isRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}
