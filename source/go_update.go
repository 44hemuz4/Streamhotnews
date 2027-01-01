package main
import (
 "context"
 "crypto/sha256"
 "encoding/base64"
 "encoding/binary"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "runtime"
 "strconv"
 "strings"
 "sync"
 "time"
 "unicode/utf16"
)

type GoReleaseAsset struct {Name string `json:"name"`; URL string `json:"browser_download_url"`; Digest string `json:"digest"`; Size int64 `json:"size"`}
type GoRelease struct {Tag string `json:"tag_name"`; Body string `json:"body"`; Draft bool `json:"draft"`; Pre bool `json:"prerelease"`; Assets []GoReleaseAsset `json:"assets"`}
type GoUpdateState struct{
 Channel string `json:"channel"`
 Version string `json:"version"`
 Latest string `json:"latest"`
 Status string `json:"status"`
 Notes string `json:"notes"`
 Error string `json:"error"`
 Available bool `json:"available"`
 Busy bool `json:"busy"`
 Installing bool `json:"installing"`
}
type GoUpdater struct {mu sync.Mutex; state GoUpdateState; cancel context.CancelFunc}
var goTagRE=regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)(-(alpha|beta|rc)\.([0-9]+))?$`)
func goTag(tag string)([5]int,bool){
 var v [5]int; m:=goTagRE.FindStringSubmatch(tag);if m==nil{return v,false}
 for i:=0;i<3;i++{x,e:=strconv.Atoi(m[i+1]);if e!=nil||x>100000{return v,false};v[i]=x}
 v[3]=map[string]int{"alpha":1,"beta":2,"rc":3,"":4}[m[5]]
 if m[6]!=""{x,e:=strconv.Atoi(m[6]);if e!=nil||x>100000{return v,false};v[4]=x};return v,true
}
func goCompare(a,b [5]int)int{for i:=range a{if a[i]>b[i]{return 1};if a[i]<b[i]{return -1}};return 0}
func goAsset(r GoRelease,repo,name string)(GoReleaseAsset,bool){
 for _,a:=range r.Assets{
  if a.Name!=name||a.Size<=0||a.Size>80<<20{continue}
  u,e:=url.Parse(a.URL);if e==nil&&u.Scheme=="https"&&u.Host=="github.com"&&u.User==nil&&u.RawQuery==""&&u.Fragment==""&&u.Path=="/44hemuz4/"+repo+"/releases/download/"+r.Tag+"/"+name{return a,true}
 }
 return GoReleaseAsset{},false
}
func goSelect(releases []GoRelease,repo,name,channel string)(GoRelease,bool){
 var out GoRelease;var best [5]int;found:=false
 for _,r:=range releases{
  v,ok:=goTag(r.Tag);if !ok||r.Draft||(r.Pre!=(v[3]!=4))||(channel=="stable"&&r.Pre){continue}
  a,ok:=goAsset(r,repo,name);if !ok{continue}
  // Future pre-releases and stable releases need a verified portable EXE.
  hash:=strings.TrimPrefix(a.Digest,"sha256:");_,hasSum:=goAsset(r,repo,name+".sha256");if b,e:=hex.DecodeString(hash);(e!=nil||len(b)!=32)&&!hasSum{continue}
  if !found||goCompare(v,best)>0{best=v;out=r;found=true}
 };return out,found
}
func goAvailable(tag,channel string)bool{
 next,ok:=goTag(tag);current,curOK:=goTag("v"+version)
 if !ok||!curOK{return false}
 return goCompare(next,current)>0||(channel=="stable"&&current[3]!=4&&next[3]==4&&goCompare(next,current)!=0)
}
func(u *GoUpdater)init(root string){
 u.mu.Lock();defer u.mu.Unlock()
 if u.state.Channel!=""{return}
 u.state=GoUpdateState{Channel:"stable",Version:version,Status:"Нажмите «Проверить обновления»"}
 if b,e:=os.ReadFile(filepath.Join(root,"update-channel.txt"));e==nil&&strings.TrimSpace(string(b))=="beta"{u.state.Channel="beta"}
}
func(u *GoUpdater)snapshot(root string)GoUpdateState{u.init(root);u.mu.Lock();defer u.mu.Unlock();return u.state}
func(u *GoUpdater)installing()bool{u.mu.Lock();defer u.mu.Unlock();return u.state.Installing}
func(u *GoUpdater)stop(){u.mu.Lock();defer u.mu.Unlock();if u.cancel!=nil{u.cancel()}}
var goUpdateHTTP=&http.Client{Timeout:8*time.Minute,CheckRedirect:func(r *http.Request,via []*http.Request)error{
 if len(via)>5||r.URL.Scheme!="https"||r.URL.User!=nil{return fmt.Errorf("Недопустимый переход")}
 switch r.URL.Hostname(){case "github.com","api.github.com","release-assets.githubusercontent.com","objects.githubusercontent.com":return nil}
 return fmt.Errorf("Недопустимый сервер обновления")
}}
func goFetch(ctx context.Context,address string)(*http.Response,error){
 r,e:=http.NewRequestWithContext(ctx,"GET",address,nil);if e!=nil{return nil,e}
 r.Header.Set("User-Agent","StreamTools/"+version);if strings.HasPrefix(address,"https://api.github.com/"){r.Header.Set("Accept","application/vnd.github+json")}
 resp,e:=goUpdateHTTP.Do(r);if e!=nil{return nil,e};if resp.StatusCode!=200{resp.Body.Close();return nil,fmt.Errorf("GitHub: HTTP %d",resp.StatusCode)};return resp,nil
}
func goReleases(ctx context.Context,repo string)([]GoRelease,error){
 r,e:=goFetch(ctx,"https://api.github.com/repos/44hemuz4/"+repo+"/releases?per_page=50");if e!=nil{return nil,e};defer r.Body.Close()
 var releases []GoRelease;e=json.NewDecoder(io.LimitReader(r.Body,4<<20)).Decode(&releases);return releases,e
}
func goDownload(ctx context.Context,root,repo,name string,release GoRelease,status func(string))(string,string,error){
 a,ok:=goAsset(release,repo,name);if !ok{return "","",fmt.Errorf("Нет совместимого EXE")}
 sum:=strings.TrimPrefix(a.Digest,"sha256:")
 if b,e:=hex.DecodeString(sum);e!=nil||len(b)!=32{
  sa,ok:=goAsset(release,repo,name+".sha256");if !ok||sa.Size>4096{return "","",fmt.Errorf("Нет SHA-256")}
  r,e:=goFetch(ctx,sa.URL);if e!=nil{return "","",e};b,e:=io.ReadAll(io.LimitReader(r.Body,4097));r.Body.Close();if e!=nil{return "","",e};f:=strings.Fields(string(b));if len(f)==0{return "","",fmt.Errorf("Пустая контрольная сумма")};sum=f[0]
 }
 if b,e:=hex.DecodeString(sum);e!=nil||len(b)!=32{return "","",fmt.Errorf("Неверная SHA-256")};sum=strings.ToLower(sum)
 f,e:=os.CreateTemp(root,"update-*.download");if e!=nil{return "","",e};p:=f.Name();success:=false;defer func(){f.Close();if !success{os.Remove(p)}}()
 r,e:=goFetch(ctx,a.URL);if e!=nil{return "","",e};defer r.Body.Close()
 h:=sha256.New();reader:=io.LimitReader(r.Body,a.Size+1);buf:=make([]byte,64<<10);var n int64;last:=time.Time{}
 for {k,er:=reader.Read(buf);if k>0{m,ew:=io.MultiWriter(f,h).Write(buf[:k]);n+=int64(m);if ew!=nil{return "","",ew};if time.Since(last)>time.Second{status(fmt.Sprintf("Загрузка: %d%%",n*100/a.Size));last=time.Now()}};if er==io.EOF{break};if er!=nil{return "","",er}}
 if n!=a.Size||hex.EncodeToString(h.Sum(nil))!=sum{return "","",fmt.Errorf("Размер или SHA-256 не совпадает")}
 if e=f.Close();e!=nil{return "","",e};check,e:=os.Open(p);if e!=nil{return "","",e};var magic [2]byte;_,e=io.ReadFull(check,magic[:]);check.Close();if e!=nil||string(magic[:])!="MZ"{return "","",fmt.Errorf("Ожидался Windows EXE")}
 success=true;return p,sum,nil
}
func goLaunchUpdate(target,staged,hash string)error{
 if runtime.GOOS!="windows"{return fmt.Errorf("Автоустановка доступна в Windows")}
 if filepath.Dir(target)!=filepath.Dir(staged){return fmt.Errorf("Пакет вне папки приложения")}
 script:=`$ErrorActionPreference='Stop'
$t=$env:ST_TARGET; $p=$env:ST_STAGE; $dir=[IO.Path]::GetDirectoryName($t); $log=Join-Path $dir 'update-result.txt'; $old=$t+'.previous'; $moved=$false
try {
 Wait-Process -Id ([int]$env:ST_PID) -Timeout 45 -ErrorAction SilentlyContinue
 if(Get-Process -Id ([int]$env:ST_PID) -ErrorAction SilentlyContinue){throw 'Application did not close'}
 if((Get-FileHash -LiteralPath $p -Algorithm SHA256).Hash -ne $env:ST_SHA){throw 'SHA256 mismatch'}
 if(Test-Path -LiteralPath $old){Remove-Item -LiteralPath $old -Force}
 Move-Item -LiteralPath $t -Destination $old; $moved=$true
 Move-Item -LiteralPath $p -Destination $t
 Start-Process -FilePath $t -WorkingDirectory $dir -ErrorAction Stop
 try{[IO.File]::WriteAllText($log,'Обновление установлено. Предыдущий EXE сохранён рядом.',[Text.Encoding]::UTF8)}catch{}
} catch {
 $err=$_.Exception.Message
 if($moved){try{if(Test-Path -LiteralPath $t){Remove-Item -LiteralPath $t -Force};Move-Item -LiteralPath $old -Destination $t;Start-Process -FilePath $t -WorkingDirectory $dir}catch{$err+='; rollback: '+$_.Exception.Message}}
 [IO.File]::WriteAllText($log,('Ошибка обновления: '+$err),[Text.Encoding]::UTF8)
} finally {if(Test-Path -LiteralPath $p){Remove-Item -LiteralPath $p -Force -ErrorAction SilentlyContinue}}
`
 u:=utf16.Encode([]rune(script));b:=make([]byte,len(u)*2);for i,v:=range u{binary.LittleEndian.PutUint16(b[i*2:],v)}
 cmd:=exec.Command("powershell.exe","-NoLogo","-NoProfile","-NonInteractive","-EncodedCommand",base64.StdEncoding.EncodeToString(b))
 cmd.Env=append(os.Environ(),"ST_TARGET="+target,"ST_STAGE="+staged,"ST_SHA="+hash,"ST_PID="+strconv.Itoa(os.Getpid()))
 configureCommand(cmd);if e:=cmd.Start();e!=nil{return e};return cmd.Process.Release()
}
func (u *GoUpdater)begin(root,repo,name,channel string,install bool)error{
 u.init(root);if channel!="stable"&&channel!="beta"{return fmt.Errorf("Неизвестный канал")}
 if install&&runtime.GOOS!="windows"{return fmt.Errorf("Автоустановка доступна в Windows")}
 u.mu.Lock()
 if u.state.Busy{u.mu.Unlock();return fmt.Errorf("Обновление уже выполняется")}
 expected:=u.state.Latest
 if install&&(u.state.Channel!=channel||!u.state.Available||expected==""){u.mu.Unlock();return fmt.Errorf("Сначала проверьте обновления выбранного канала")}
 if e:=os.WriteFile(filepath.Join(root,"update-channel.txt"),[]byte(channel),0600);e!=nil{u.mu.Unlock();return e}
 ctx,cancel:=context.WithTimeout(context.Background(),12*time.Minute);u.cancel=cancel
 u.state=GoUpdateState{Channel:channel,Version:version,Status:"Проверяю GitHub…",Busy:true,Installing:install};u.mu.Unlock()
 go func(){
  launching:=false
  defer func(){cancel();if !launching{u.mu.Lock();u.state.Busy=false;u.state.Installing=false;u.cancel=nil;u.mu.Unlock()}}()
  status:=func(s string){u.mu.Lock();u.state.Status=s;u.mu.Unlock()}
  fail:=func(e error){u.mu.Lock();u.state.Status="Обновление не установлено";u.state.Error=e.Error();u.mu.Unlock()}
  releases,e:=goReleases(ctx,repo);if e!=nil{fail(e);return};r,ok:=goSelect(releases,repo,name,channel);if !ok{fail(fmt.Errorf("Нет совместимого релиза"));return}
  available:=goAvailable(r.Tag,channel)
  u.mu.Lock();u.state.Latest=r.Tag;u.state.Notes=string([]rune(r.Body)[:min(3500,len([]rune(r.Body)))]);u.state.Available=available;u.mu.Unlock()
  if !available{if channel=="beta"&&!r.Pre{status("Актуальная стабильная версия. Новых Beta пока нет.")}else{status("Установлена актуальная версия")};return}
  if !install{status("Доступна версия "+r.Tag);return}
  if expected!=r.Tag{fail(fmt.Errorf("Версия изменилась. Проверьте обновления ещё раз."));return}
  p,hash,e:=goDownload(ctx,root,repo,name,r,status);if e!=nil{fail(e);return}
  if ctx.Err()!=nil{os.Remove(p);fail(ctx.Err());return}
  target,e:=os.Executable();if e==nil{e=goLaunchUpdate(target,p,hash)}
  if e!=nil{os.Remove(p);fail(e);return};launching=true;status("Перезапуск для установки…");requestExit()
 }()
 return nil
}
func goUpdateResult(root string)string{b,e:=os.ReadFile(filepath.Join(root,"update-result.txt"));if e!=nil{return ""};return string(b)}
