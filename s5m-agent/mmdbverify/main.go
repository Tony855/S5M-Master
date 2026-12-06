package main

import (
	"fmt"
	"os"

	"github.com/oschwald/maxminddb-golang"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mmdb-verify <database.mmdb>")
		os.Exit(2)
	}
	reader, err := maxminddb.Open(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid MaxMind DB: %v\n", err)
		os.Exit(1)
	}
	defer reader.Close()
	fmt.Printf("valid MaxMind DB: type=%s build_epoch=%d\n",
		reader.Metadata.DatabaseType, reader.Metadata.BuildEpoch)
}
