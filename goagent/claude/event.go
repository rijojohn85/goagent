package claude

import (
	"bufio"
	"io"
	"strings"
)

func readEvents(r io.Reader, handle func(name string, data []byte) error) error {
	scanner := bufio.NewScanner(r)
	var name string
	var data []string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if name != "" && len(data) > 0 {
				if err := handle(name, []byte(strings.Join(data, "\n"))); err != nil {
					return err
				}
			}
			name = ""
			data = nil
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		field = strings.TrimSpace(field)
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "data":
			data = append(data, value)
		}
	}
	return scanner.Err()
}
