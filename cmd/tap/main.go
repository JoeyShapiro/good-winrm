package main

import (
	"flag"
	"fmt"
	"os"
)

const usage = `usage: tap [user@]<target> [--cred NAME | --user USER] [--port N] [--command CMD]
       tap winrm [user@]host [--cred NAME | --user USER] [--port N] [--command CMD]
       tap ssh [user@]host [--cred NAME | --user USER] [--port N] [--command CMD]
       tap serial device [--baud RATE]
       tap vnc [user@]host [--cred NAME] [--port N] [--ssh-port N]
       tap add target <name> <winrm|ssh|vnc> <address> [--port N]
       tap add cred <name> <username>
       tap remove <target|cred> <name>
       tap remove host <host> [--port N]
       tap passwd
       tap list
`

// Words that can't be target or cred names, since they mean something else first.
var reserved = []string{"add", "remove", "list", "passwd", "help", "winrm", "ssh", "serial", "vnc"}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	switch args := os.Args[2:]; os.Args[1] {
	case "add":
		return runAdd(args)
	case "remove":
		return runRemove(args)
	case "list":
		return runList(args)
	case "passwd":
		return runPasswd(args)
	case "vnc":
		return runVnc(args)
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
		return nil
	default:
		return runConnect(os.Args[1:])
	}
}

// newFlagSet makes a flag set that prints the usage on errors.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, usage)
		fs.PrintDefaults()
	}
	return fs
}

// parseArgs parses flags anywhere among the positional arguments, which
// flag doesn't do by itself since it stops at the first positional one.
func parseArgs(fs *flag.FlagSet, args []string) []string {
	var positional []string
	for {
		fs.Parse(args)
		if fs.NArg() == 0 {
			return positional
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// exitUsage prints the usage and exits like flag does on a bad argument.
func exitUsage(fs *flag.FlagSet) {
	fs.Usage()
	os.Exit(2)
}
