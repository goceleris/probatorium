package main

import "os"

// stallcapMode runs the capture's own modes of this binary and exits; with any other arguments it returns and the server starts.
//
//	<binary> -stallcap-helper -cell DIR -sut-pid N [-max-life S] [-control-trace 1]   (root, started by the harness)
//	<binary> -stallcap-fold -cell DIR                                                 (root, after the columns)
func stallcapMode(args []string) {
	if len(args) == 0 {
		return
	}
	switch args[0] {
	case "-stallcap-helper":
		os.Exit(stallcapHelper(args[1:]))
	case "-stallcap-fold":
		os.Exit(stallcapFold(args[1:]))
	}
}
