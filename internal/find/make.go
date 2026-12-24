package find

// What packaging/titles needs to make the catalogue by the same rules as it is read.

// Cut gives the folded words of a name.
func Cut(name string) []string {
	var f folded
	f.fold(name)
	out := make([]string, f.len())
	for i := range out {
		out[i] = string(f.word(i))
	}
	return out
}

// Sound gives words as one string, so that spellings that sound the same are the same.
func Sound(words []string) string {
	var b []byte
	for _, w := range words {
		b = append(b, w...)
	}
	return string(sound(nil, narrow(nil, b)))
}

// Place is where a name says it stands in its series. Base is how many words come before that.
type Place struct {
	Season, Part int
	Final        bool
	Base         int
	Bare         int // a last word that is only a number, which may be a season
}

func PlaceOf(words []string) Place {
	p := split(words)
	out := Place{Season: p.season, Part: p.part, Final: p.final, Base: p.cut}
	if p.open >= 0 && p.season == 0 {
		out.Bare = numOf(words[p.open]).n
		if p.mask == 0 {
			out.Base = p.open
		}
	}
	return out
}

// StudioKind is the kind of what a studio made.
func StudioKind(name string) string { return kindKey("studio:" + name) }
