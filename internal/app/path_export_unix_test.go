//go:build unix

package app

func ExtractShellPATHForTest(out string, truncated bool) string {
	return extractShellPATH(out, truncated)
}
