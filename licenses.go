package main

import _ "embed"

// License notices travel inside the standalone EXE, including when distributed without a ZIP.
//
//go:embed build/licenses.txt
var licenseNotices []byte
