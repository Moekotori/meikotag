package decoderpath

// FPCalc deliberately ignores the working directory and all media paths.
func FPCalc() string {
	name := program("fpcalc")
	if p := beside(name); installed(p) {
		return p
	}
	return search(name)
}
