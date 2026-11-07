package main

import (
	"errors"
	"fmt"
	"unicode"
)

func validateName(name string) error {
	if name == "" || len(name) > maxNameLen {
		return fmt.Errorf("must be 1-%d bytes", maxNameLen)
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return errors.New("only letters, digits, '_' and '-' are allowed")
		}
	}
	return nil
}
