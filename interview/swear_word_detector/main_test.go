package main

import "testing"

func TestDetector(t *testing.T) {
	tests := []struct {
		name    string
		words   []string
		message string
		want    bool
	}{
		{
			name:    "Test 1",
			words:   []string{"hello", "world"},
			message: "I love you world",
			want:    true,
		},
		{
			name:    "Test 2",
			words:   []string{"worlds"},
			message: "hello world",
			want:    false,
		},
		{
			name:    "word at start",
			words:   []string{"world"},
			message: "world hi",
			want:    true,
		},
		{
			name:    "punctuation around word",
			words:   []string{"world"},
			message: "hi,world!",
			want:    true,
		},
		{
			name:    "longer word does not match",
			words:   []string{"world"},
			message: "worldwide",
			want:    false,
		},
		{
			name:    "shorter word does not match",
			words:   []string{"world"},
			message: "worl",
			want:    false,
		},
		{
			name:    "entry is a prefix of a message word",
			words:   []string{"ass"},
			message: "assassin",
			want:    false,
		},
		{
			name:    "entry shares a prefix with another entry",
			words:   []string{"ass", "assassin"},
			message: "an assassin",
			want:    true,
		},
		{
			name:    "case is ignored",
			words:   []string{"World"},
			message: "HELLO wOrLd",
			want:    true,
		},
		{
			name:    "case is ignored outside ASCII",
			words:   []string{"привет"},
			message: "Ну ПРИВЕТ!",
			want:    true,
		},
		{
			name:    "empty message",
			words:   []string{"world"},
			message: "",
			want:    false,
		},
		{
			name:    "empty dictionary",
			words:   nil,
			message: "hello world",
			want:    false,
		},
		{
			name:    "entries without letters are skipped",
			words:   []string{"", " ", "!!"},
			message: "hello, world !!",
			want:    false,
		},
		{
			name:    "phrase across any separators",
			words:   []string{"Bad  Word"},
			message: "this is a bad,\tword",
			want:    true,
		},
		{
			name:    "phrase with a word in between",
			words:   []string{"bad word"},
			message: "bad good word",
			want:    false,
		},
		{
			name:    "phrase restarts on a repeated word",
			words:   []string{"bad word"},
			message: "bad bad word",
			want:    true,
		},
		{
			name:    "part of a phrase alone",
			words:   []string{"bad word"},
			message: "bad",
			want:    false,
		},
		{
			name:    "phrase starts inside a failed phrase",
			words:   []string{"a b c", "b d"},
			message: "a b d",
			want:    true,
		},
		{
			name:    "inner substring",
			words:   []string{"bad word"},
			message: "bad bad word",
			want:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := NewDetector(tt.words)
			if got := d.Contains(tt.message); got != tt.want {
				t.Fatalf("got %v, but want %v", got, tt.want)
			}
		})
	}
}
