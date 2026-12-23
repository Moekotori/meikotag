package media

import "os"

// InspectFields reads unindexed donor files without loading picture bodies
// on the common MP3 and FLAC paths. Only Read produces an editable record.
func InspectFields(path string) (Summary, Tags, error) {
	format := fileFormat(path)
	if format == "MP3" || format == "FLAC" {
		f, err := os.Open(path)
		if err != nil {
			return Summary{}, nil, err
		}
		r := Record{Summary: Summary{Path: path, Format: format}, Tags: Tags{}}
		r.Stamp, err = regularStamp(f.Stat())
		if err == nil {
			r.identify(f)
			if format == "MP3" {
				err = scanMPEG(f, &r, scanFieldsAndStream)
			} else {
				err = flacBlockData(f, &r, true, false, true)
			}
		}
		f.Close()
		if err == nil {
			r.finishRead(false)
			return r.Summary, r.Tags, nil
		}
	}
	r, err := Read(path)
	return r.Summary, r.Tags, err
}

// TextFields is a read-only projection for filters and extra columns. It
// cannot serve as a Save input. In particular it does not contain pictures.
func TextFields(t Summary) (Tags, error) {
	if err := sameFile(t.Path, t.Stamp); err != nil {
		return nil, err
	}
	switch t.Format {
	case "FLAC", "MP3":
		f, err := os.Open(t.Path)
		if err != nil {
			return nil, err
		}
		r := Record{Summary: t, Tags: Tags{}}
		if t.Format == "MP3" {
			err = scanMPEG(f, &r, scanFields)
		} else {
			err = flacBlockData(f, &r, true, false, true)
		}
		f.Close()
		if err == nil {
			return r.Tags, sameFile(t.Path, t.Stamp)
		}
	}
	// Unusual tag layouts use the same decoder as the inspector.
	r, err := Read(t.Path)
	if err != nil {
		return nil, err
	}
	if r.Stamp != t.Stamp {
		return nil, ErrChanged
	}
	return r.Tags, nil
}
