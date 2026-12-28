package iam

import (
	_ "embed"
	"strings"
)

//go:embed commonpasswords/ncsc.txt
var commonPasswords string

// The list is https://github.com/danielmiessler/SecLists/tree/1a7bb912, lowercase and sorted.
func isGuessable(username, password string) bool {
	password = strings.ToLower(password)

	return password == username || strings.Contains("\n"+commonPasswords, "\n"+password+"\n")
}
