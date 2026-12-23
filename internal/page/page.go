// Package page holds what draws a review in a browser. Nothing serves it to a
// user yet, apart from the trial in the evaluation.
package page

import "embed"

// Files are the script and the style of the cards, in the folder files.
//
//go:embed files
var Files embed.FS
