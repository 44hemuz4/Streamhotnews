package main
import (
 "context"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "time"
)
const defaultTextModel="qwen2.5:1.5b"
// Local Ollama is shared with other apps. Never delete its cache or stop an existing server.
var ollamaSetupHTTP=&http.Client{Transport:&http.Transport{Proxy:nil,MaxIdleConns:2,IdleConnTimeout:10*time.Second},CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
func ollamaTags(ctx context.Context)(map[string]bool,error){
 ctx,cancel:=context.WithTimeout(ctx,3*time.Second);defer cancel()
 req,e:=http.NewRequestWithContext(ctx,"GET","http://127.0.0.1:11434/api/tags",nil);if e!=nil{return nil,e}
 r,e:=ollamaSetupHTTP.Do(req);if e!=nil{return nil,e};defer r.Body.Close()
 if r.StatusCode!=200{return nil,fmt.Errorf("Ollama: HTTP %d",r.StatusCode)}
 var v struct{Models []struct{Name string;Model string}}
 if e=json.NewDecoder(io.LimitReader(r.Body,2<<20)).Decode(&v);e!=nil{return nil,e}
 out:=map[string]bool{};for _,m:=range v.Models{out[m.Name]=true;out[m.Model]=true};return out,nil
}
func hasOllamaModel(tags map[string]bool,name string)bool{return tags[name]||(!strings.Contains(name,":")&&tags[name+":latest"])}
func ollamaExecutable()string{
 if p,e:=exec.LookPath("ollama.exe");e==nil{return p}
 if p,e:=exec.LookPath("ollama");e==nil{return p}
 if d:=os.Getenv("LOCALAPPDATA");d!=""{p:=filepath.Join(d,"Programs","Ollama","ollama.exe");if regularFile(p){return p}}
 return ""
}
func (a *App) ensureOllama(ctx context.Context,allowInstall bool,status func(string))error{
 if _,e:=ollamaTags(ctx);e==nil{return nil}
 if e:=ctx.Err();e!=nil{return e}
 exe:=ollamaExecutable()
 if exe==""{
  if !allowInstall{return fmt.Errorf("Ollama не установлена. Нажмите «Переустановить модель» для установки через WinGet или установите с ollama.com/download/windows.")}
  winget,e:=exec.LookPath("winget.exe");if e!=nil{return fmt.Errorf("WinGet не найден. Установите Ollama с ollama.com/download/windows, затем повторите.")}
  status("Устанавливаю Ollama через WinGet (может занять несколько минут)…")
  cmd:=exec.CommandContext(ctx,winget,"install","--id","Ollama.Ollama","--exact","--source","winget","--scope","user","--silent","--disable-interactivity","--accept-package-agreements","--accept-source-agreements")
  configureCommand(cmd)
  if e=cmd.Run();e!=nil{return fmt.Errorf("Установка Ollama через WinGet: %v. Можно установить вручную с ollama.com/download/windows.",e)}
  exe=ollamaExecutable()
  if _,e=ollamaTags(ctx);e==nil{return nil}
  if exe==""{return fmt.Errorf("Ollama установлена, но EXE пока не найден. Запустите Ollama из меню Пуск и повторите.")}
 }
 status("Запускаю локальную Ollama…")
 // Own only the process we launch; the app's shutdown cancels it.
 a.mu.Lock()
 if ctx.Err()!=nil{a.mu.Unlock();return ctx.Err()}
 if a.ollamaCancel==nil{
  life,cancel:=context.WithCancel(context.Background())
  cmd:=exec.CommandContext(life,exe,"serve");configureCommand(cmd)
  if e:=cmd.Start();e!=nil{cancel();a.mu.Unlock();return fmt.Errorf("Запуск Ollama: %w",e)}
  a.ollamaCancel=cancel
  a.ollamaCmd=cmd
  go func(){cmd.Wait();a.mu.Lock();if a.ollamaCmd==cmd{a.ollamaCancel=nil;a.ollamaCmd=nil};a.mu.Unlock()}()
 }
 a.mu.Unlock()
 deadline:=time.Now().Add(25*time.Second)
 for time.Now().Before(deadline){
  if _,e:=ollamaTags(ctx);e==nil{return nil}
  select{case <-ctx.Done():return ctx.Err();case <-time.After(time.Second):}
 }
 return fmt.Errorf("Локальная Ollama не отвечает. Запустите её из меню Пуск и повторите.")
}
func pullOllama(ctx context.Context,model string,status func(string))error{
 status("Проверяю и скачиваю "+model+" через Ollama…")
 b,_:=json.Marshal(map[string]any{"model":model,"stream":true})
 req,e:=http.NewRequestWithContext(ctx,"POST","http://127.0.0.1:11434/api/pull",strings.NewReader(string(b)));if e!=nil{return e}
 req.Header.Set("Content-Type","application/json")
 r,e:=ollamaSetupHTTP.Do(req);if e!=nil{return e};defer r.Body.Close()
 if r.StatusCode!=200{return fmt.Errorf("Ollama pull: HTTP %d",r.StatusCode)}
 d:=json.NewDecoder(io.LimitReader(r.Body,32<<20));last:=time.Time{}
 for{
  var v struct{Status,Error string;Total,Completed int64}
  if e=d.Decode(&v);e!=nil{return fmt.Errorf("Загрузка модели Ollama не завершена: %w",e)}
  if v.Error!=""{return fmt.Errorf("Ollama: %s",cut(v.Error,400))}
  if v.Status=="success"{return nil}
  if time.Since(last)>time.Second{
   if v.Total>0{status(fmt.Sprintf("Ollama %s: %d%% (%d/%d МБ)",model,v.Completed*100/v.Total,v.Completed>>20,v.Total>>20))}else{status("Ollama: "+v.Status)}
   last=time.Now()
  }
 }
}
// Older Beta migration made missing relative default paths absolute. Repair those as defaults.
func standardSpeech(c Config)bool{
 if c.Whisper==whisperExe&&c.SpeechModel==whisperModel{return true}
 return filepath.Base(c.Whisper)=="whisper-cli.exe"&&filepath.Base(c.SpeechModel)=="ggml-base-q5_1.bin"&&filepath.Clean(filepath.Dir(c.Whisper))==filepath.Clean(filepath.Dir(c.SpeechModel))&&filepath.Base(filepath.Dir(c.Whisper))=="whisper"
}
func (a *App) beginModelsLocked(c Config,force bool)error{
 if a.running||a.busy||a.lockJob||(a.updating||a.goUpdater.installing())||a.modelStatus.Busy{return fmt.Errorf("Поставьте анализ на паузу и дождитесь завершения задачи")}
 if force{c.Whisper=whisperExe;c.SpeechModel=whisperModel;c.Model=defaultTextModel}
 ctx,cancel:=context.WithTimeout(context.Background(),60*time.Minute)
 a.modelCancel=cancel
 a.lastError=""
 a.modelStatus=ModelStatus{Busy:true,Status:"Подготовка компонентов…"}
 go func(){
  defer cancel()
  status:=func(s string){a.mu.Lock();a.modelStatus.Status=s;a.mu.Unlock()}
  e:=func()error{
   if force||!whisperReady(a.root,c.Whisper,c.SpeechModel){
    if !standardSpeech(c){return fmt.Errorf("Укажите рабочие пользовательские пути или переустановите стандартную модель")}
    if e:=installWhisper(ctx,a.root,status);e!=nil{return e}
    c.Whisper=whisperExe;c.SpeechModel=whisperModel
    // Save repaired speech paths even if Ollama setup later needs a manual step.
    a.mu.Lock();e:=a.save(c);if e==nil{a.config=c};a.mu.Unlock();if e!=nil{return e}
   }
   if e:=a.ensureOllama(ctx,force,status);e!=nil{return e}
   tags,e:=ollamaTags(ctx);if e!=nil{return e}
   if force||!hasOllamaModel(tags,c.Model){
    if c.Model!=defaultTextModel{return fmt.Errorf("Пользовательская модель %s не установлена. Скачайте её через Ollama или переустановите стандартную.",c.Model)}
    if e:=pullOllama(ctx,c.Model,status);e!=nil{return e}
   }
   tags,e=ollamaTags(ctx);if e!=nil{return e}
   if !hasOllamaModel(tags,c.Model){return fmt.Errorf("Ollama не видит модель %s",c.Model)}
   return nil
  }()
  a.mu.Lock();defer a.mu.Unlock()
  if e==nil{e=a.save(c);if e==nil{a.config=c}}
  a.modelStatus=ModelStatus{Status:"Компоненты готовы. Нажмите «Включить анализ»."}
  if e!=nil{a.modelStatus.Status="Установка не завершена";a.modelStatus.Error=cut(e.Error(),500)}
  a.modelCancel=nil
 }()
 return nil
}
func (a *App) cancelModels(){
 a.mu.Lock();defer a.mu.Unlock()
 if a.modelCancel!=nil{a.modelCancel()}
}
func (a *App) shutdownModels(){
 a.mu.Lock();defer a.mu.Unlock()
 if a.modelCancel!=nil{a.modelCancel()}
 if a.ollamaCancel!=nil{a.ollamaCancel()}
}
