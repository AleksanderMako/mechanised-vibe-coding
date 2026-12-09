package use

import (
	stdtime "time"

	"example.com/signature/calc"
)

// Wait calls Delay from a file that imports time under another name.
func Wait() stdtime.Duration {
	return calc.Delay(stdtime.Minute) // rf:delay-alias
}
