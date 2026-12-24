//go:build race

package find

func init() { every = 12 } // everything is many times slower then
