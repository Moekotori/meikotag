package library

import (
    "context"
    "sync"
    "meikotag/internal/media"
)

// FieldReader is shared by a window's visible cells, explicit filters and
// sort jobs. Cached maps are read-only. Never retain artwork, lyrics, or
// very large values. File stamps and paths prevent stale rowid reuse.
type FieldReader struct{
    slots chan struct{}
    mu sync.Mutex
    entries map[fieldKey]media.Tags
    fifo []fieldKey
    next int
}
type fieldKey struct{path string;stamp media.Stamp}
func NewFieldReader()*FieldReader{return &FieldReader{slots:make(chan struct{},2),entries:make(map[fieldKey]media.Tags)}}

func(r *FieldReader)Read(ctx context.Context,t media.Summary)(media.Summary,media.Tags,error){
    if ctx.Err()!=nil{return t,nil,ctx.Err()}
    if t.Modified<0{
        // A library snapshot can be incomplete. Never call an unverified
        // field "empty" just because ECHO had no value.
        select{case r.slots<-struct{}{}:case <-ctx.Done():return t,nil,ctx.Err()}
        defer func(){<-r.slots}()
        rec,err:=media.Read(t.Path)
        if err!=nil{return t,nil,err}
        rec.ID=t.ID
        return rec.Summary,rec.Tags,ctx.Err()
    }
    key:=fieldKey{t.Path,t.Stamp}
    r.mu.Lock()
    tags,ok:=r.entries[key]
    r.mu.Unlock()
    if ok{return t,tags,nil}
    select{case r.slots<-struct{}{}:case <-ctx.Done():return t,nil,ctx.Err()}
    defer func(){<-r.slots}()
    tags,err:=media.TextFields(t)
    if err!=nil{return t,nil,err}
    total:=0
    for k,vs:=range tags{
        if media.IsLyrics(k){delete(tags,k);continue}
        total+=len(k)+64
        for _,s:=range vs{total+=len(s)+16}
    }
    if total<=16<<10&&ctx.Err()==nil{
        r.mu.Lock()
        if _,exists:=r.entries[key];!exists{
            if len(r.fifo)>=512{
                delete(r.entries,r.fifo[r.next])
                r.fifo[r.next]=key
                r.next=(r.next+1)%len(r.fifo)
            }else{r.fifo=append(r.fifo,key)}
            r.entries[key]=tags
        }
        r.mu.Unlock()
    }
    return t,tags,ctx.Err()
}
