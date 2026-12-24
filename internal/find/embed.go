//go:build !apart

package find

import _ "embed"

// Titles is the catalogue, for Open. Ask internal/data for it: the Mac package keeps it elsewhere.
//
//go:embed titles.txt
var Titles []byte
