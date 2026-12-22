package organize

import (
    "path/filepath"
    "strconv"
    "strings"

    "meikotag/internal/media"
)

// Warn before inferring album credits from track credits. Group actual
// discs separately: a partial disc or a compilation needs human review.
func (p *Program) CreditWarnings(files []media.Record)[]string{
    for _,step:=range p.code{
        if step.Field=="ALBUMARTIST"&&step.From=="ARTIST"&&(step.Op=="copy"||step.Op=="copyEmpty"){
            return reviewCredits(files)
        }
    }
    return nil
}
func reviewCredits(files []media.Record)[]string{
    type group struct{
        artist,warning string
        total int
        numbers map[int]bool
    }
    groups:=map[string]*group{}
    refs:=make([]*group,len(files))
    for i,r:=range files{
        album:=fold(r.Tags.First("ALBUM"))
        disc:=number(r.Tags.First("DISCNUMBER"))
        key:=filepath.Dir(r.Path)+"\x00"+album+"\x00"+disc
        g:=groups[key]
        if g==nil{g=&group{numbers:map[int]bool{}};groups[key]=g}
        refs[i]=g
        name:=fold(strings.Join(r.Tags["ARTIST"]," / "))
        albumArtist:=fold(strings.Join(r.Tags["ALBUMARTIST"]," / "))
        if album==""||name==""||len(r.Tags["ARTIST"])!=1||g.artist!=""&&g.artist!=name||albumArtist!=""&&name!=albumArtist || r.Tags.First("COMPILATION")=="1"{
            g.warning="合辑、合作或署名不一致，请核对专辑艺术家"
        }
        g.artist=name
        track,total,_:=strings.Cut(r.Tags.First("TRACKNUMBER"),"/")
        if total==""{total=r.Tags.First("TRACKTOTAL")}
        n,_:=strconv.Atoi(track)
        size,_:=strconv.Atoi(total)
        if size>0{if g.total!=0&&g.total!=size{g.warning="总音轨数不一致，请核对专辑艺术家"};g.total=size}
        if g.numbers[n]&&g.warning==""{g.warning="缺少或重复音轨号，请核对专辑艺术家"}
        g.numbers[n]=true
    }
    out:=make([]string,len(files))
    for i,g:=range refs{
        out[i]=g.warning
        if out[i]==""&&(g.numbers[0]||g.total==0||len(g.numbers)!=g.total){out[i]="无法确认选中整碟，请核对专辑艺术家"}
    }
    return out
}
