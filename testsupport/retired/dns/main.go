// Command dns prints the reviewed test hostnames for offline policy compilation.
// It does not resolve names or make network requests.
package main

import (
	"fmt"

	"uuuaigc.com/api/testsupport/retired"
)

func main() {
	for _, host := range retired.DNSHosts() {
		fmt.Println(host)
	}
}
