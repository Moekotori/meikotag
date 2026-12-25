package organize

import "fmt"

// Fingerprints identify a similar sound, never the mastering or edition.
func AcousticFinding(a, b Song, first, second int, similarity float64) Finding {
	why := mismatch(a, b)
	kind := LikelyCopies
	switch {
	case why != "":
		kind = Editions
	case a.EditionIDs.Conflict(b.EditionIDs, false) != "":
		kind = Releases
		why = "发行或轨位标识不同"
	case different(a.album, b.album):
		kind = Verify
		why = "专辑名不同，请核对发行"
	case similarity < .87:
		kind = Verify
		why = "需试听核对"
	default:
		why = "请核对母带和现场版本"
	}
	return Finding{kind, fmt.Sprintf("指纹相似度 %.1f%% · 相差 %.1f 秒 · %s", similarity*100, float64(delta(a, b))/1000, why), []int{first, second}}
}
