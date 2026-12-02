package requestimport

import (
	"fmt"
	"strings"
)

func lexPowerShell(input string) ([]string, error) {
	input = strings.TrimSpace(input)
	var (
		tokens   []string
		current  strings.Builder
		hasToken bool
	)
	flush := func() {
		if hasToken {
			tokens = append(tokens, current.String())
			current.Reset()
			hasToken = false
		}
	}

	for i := 0; i < len(input); {
		switch c := input[i]; c {
		case ' ', '\t', '\r':
			flush()
			i++
		case '\n':
			return nil, fmt.Errorf("only one command is supported")
		case '`':
			if i+1 >= len(input) {
				return nil, fmt.Errorf("dangling escape")
			}
			next := input[i+1]
			switch {
			case next == '\n':
				i += 2
			case next == '\r' && i+2 < len(input) && input[i+2] == '\n':
				i += 3
			default:
				current.WriteByte(next)
				hasToken = true
				i += 2
			}
		case '\'':
			i++
			closed := false
			for i < len(input) {
				if input[i] == '\'' {
					if i+1 < len(input) && input[i+1] == '\'' {
						current.WriteByte('\'')
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				current.WriteByte(input[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated single quote")
			}
			hasToken = true
		case '"':
			next, err := scanPowerShellDoubleQuoted(input, i, &current)
			if err != nil {
				return nil, err
			}
			i = next
			hasToken = true
		case '|', ';', '<', '>', '&':
			return nil, fmt.Errorf("shell operators are not supported")
		case '$':
			return nil, fmt.Errorf("variables and subexpressions are not supported")
		case '(', ')', '{', '}':
			return nil, fmt.Errorf("subexpressions and script blocks are not supported")
		default:
			current.WriteByte(c)
			hasToken = true
			i++
		}
	}
	flush()
	return tokens, nil
}

func scanPowerShellDoubleQuoted(input string, start int, current *strings.Builder) (int, error) {
	for i := start + 1; i < len(input); {
		switch c := input[i]; c {
		case '"':
			return i + 1, nil
		case '`':
			if i+1 >= len(input) {
				return 0, fmt.Errorf("unterminated double quote")
			}
			next := input[i+1]
			switch next {
			case '\n':
				i += 2
			case '\r':
				if i+2 < len(input) && input[i+2] == '\n' {
					i += 3
				} else {
					current.WriteByte('`')
					i++
				}
			case 'n':
				current.WriteByte('\n')
				i += 2
			case 'r':
				current.WriteByte('\r')
				i += 2
			case 't':
				current.WriteByte('\t')
				i += 2
			default:
				current.WriteByte(next)
				i += 2
			}
		case '$':
			return 0, fmt.Errorf("variables and subexpressions are not supported")
		default:
			current.WriteByte(c)
			i++
		}
	}
	return 0, fmt.Errorf("unterminated double quote")
}
