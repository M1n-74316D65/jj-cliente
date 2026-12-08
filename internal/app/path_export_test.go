package app

func SetStandardPATHDirsForTest(fn func([]string) []string) func() {
	prev := standardPATHDirsFunc
	standardPATHDirsFunc = fn
	return func() {
		standardPATHDirsFunc = prev
	}
}
