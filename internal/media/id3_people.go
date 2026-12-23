package media

import (
	"errors"
	"maps"
	"slices"
	"strings"
)

type personCredit struct {
	role, name, key string
	musician        bool
}

func peopleFrame(id string) bool { return id == "IPLS" || id == "TIPL" || id == "TMCL" }

func roleLabel(key string) (string, bool) {
	switch key {
	case "ARRANGER":
		return "arranger", false
	case "PRODUCER":
		return "producer", false
	case "ENGINEER":
		return "engineer", false
	case "MIXER":
		return "mix", false
	case "DJMIXER":
		return "DJ-mix", false
	}
	if role, ok := strings.CutPrefix(key, "PERFORMER:"); ok {
		return strings.ToLower(role), true
	}
	return "", false
}

func personKey(role string, musician bool) (string, bool) {
	if !musician {
		switch strings.ToLower(role) {
		case "arranger", "producer", "engineer":
			return strings.ToUpper(role), false
		case "mix", "mixer":
			return "MIXER", false
		case "dj-mix":
			return "DJMIXER", false
		}
	}
	return "PERFORMER:" + strings.ToUpper(role), true
}

func (t *idTag) people(id string, b []byte, r *Record) {
	if len(b) < 2 || b[0] > 3 {
		t.badRoles = true
		return
	}
	enc := frameOrder(b[0], b[1:])
	rest := b[1:]
	for len(rest) > 0 {
		if len(t.credits) >= 8192 {
			t.badRoles = true
			return
		}
		role, tail := splitText(enc, rest)
		if role == "" || len(role) > 240 || len(tail) == 0 {
			t.badRoles = true
			return
		}
		name, tail := splitText(enc, tail)
		if name == "" {
			t.badRoles = true
			return
		}
		key, player := personKey(role, id == "TMCL")
		t.credits = append(t.credits, personCredit{role, name, key, player})
		r.Tags[key] = append(r.Tags[key], name)
		rest = tail
	}
}

// Only touch a role list when one of its members changed. Leave all other
// credits in their original order, including unrecognized instrument names.
func (t idTag) putPeople(tags Tags, version, enc byte, converting bool, push func(string, []byte)) (bool, error) {
	needs := false
	for k := range tags {
		if role, _ := roleLabel(k); role != "" {
			needs = true
			break
		}
	}
	if !needs {
		return false, nil
	}
	if t.badRoles {
		return false, errors.New("人员署名不完整，已停止修改参与者")
	}
	var participants, players []string
	add := func(p personCredit) {
		if version == 4 && p.musician {
			players = append(players, p.role, p.name)
		} else {
			participants = append(participants, p.role, p.name)
		}
	}
	for _, p := range t.credits {
		if _, ok := tags[p.key]; !ok || converting {
			add(p)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(tags)) {
		role, player := roleLabel(k)
		if role == "" || converting {
			continue
		}
		for _, name := range tags[k] {
			add(personCredit{role, name, k, player})
		}
	}
	emit := func(id string, pairs []string) {
		if len(pairs) == 0 {
			return
		}
		b := []byte{enc}
		for i, s := range pairs {
			b = append(b, encodeText(enc, s, i+1 < len(pairs))...)
		}
		push(id, b)
	}
	if version == 3 {
		emit("IPLS", participants)
	} else {
		emit("TIPL", participants)
		emit("TMCL", players)
	}
	return true, nil
}
