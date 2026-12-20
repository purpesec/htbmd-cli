package cli

import (
	"encoding/json"
	"fmt"
	"os"
)

func printJSON(data any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		fmt.Fprintln(os.Stderr, "Error writing JSON:", err)
		return 1
	}
	return 0
}
