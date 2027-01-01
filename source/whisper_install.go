package main

import (
 "archive/zip"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "fmt"
 "io"
 "net/http"
 "os"
 "path"
 "path/filepath"
 "strings"
 "time"
)

const whisperExe = "whisper/whisper-cli.exe"
const whisperModel = "whisper/ggml-base-q5_1.bin"
const whisperZipURL = "https://github.com/ggml-org/whisper.cpp/releases/download/v1.8.2/whisper-bin-x64.zip"
const whisperZipSHA = "b1514ebc099765e39fa37eb780b92a140a94c86bb0b3b3d98226b38825979732"
const whisperModelURL = "https://huggingface.co/ggerganov/whisper.cpp/resolve/0b364b566045a405be7225ee1e415a073e04da77/ggml-base-q5_1.bin"
const whisperModelSHA = "422f1ae452ade6f30a004d7e5c6a43195e4433bc370bf23fac9cc591f01a8898"

type ModelStatus struct {
 Busy bool `json:"busy"`
 Status string `json:"status"`
 Error string `json:"error"`
}
func managedWhisper(root string) string { return filepath.Join(root,"assets","whisper") }
func componentPath(root,p string) string {
 if filepath.IsAbs(p) { return p }
 rel:=filepath.FromSlash(p)
 if p==whisperExe || p==whisperModel {
  // A managed installation is a unit: never mix DLLs and weights across folders.
  if st,e:=os.Stat(managedWhisper(root)); e==nil && st.IsDir() {return filepath.Join(root,"assets",rel)}
 }
 return filepath.Join(root,rel)
}
func regularFile(p string) bool { f,e:=os.Stat(p); return e==nil && f.Mode().IsRegular() && f.Size()>0 }
func fileSHA(p string) (string,error) {
 f,e:=os.Open(p); if e!=nil{return "",e}; defer f.Close()
 h:=sha256.New(); if _,e=io.Copy(h,f);e!=nil{return "",e}; return hex.EncodeToString(h.Sum(nil)),nil
}
func whisperReady(root,exe,model string) bool {
 ep,mp:=componentPath(root,exe),componentPath(root,model)
 if !regularFile(ep)||!regularFile(mp){return false}
 if model==whisperModel { sum,e:=fileSHA(mp); if e!=nil||sum!=whisperModelSHA{return false} }
 if exe==whisperExe {
  // The official Windows package has whisper.dll and ggml DLLs beside the executable.
  if !regularFile(filepath.Join(filepath.Dir(ep),"whisper.dll")) {return false}
  matches,_:=filepath.Glob(filepath.Join(filepath.Dir(ep),"ggml*.dll")); if len(matches)==0{return false}
  if b,e:=os.ReadFile(filepath.Join(filepath.Dir(ep),"checksums.sha256"));e==nil{
   for _,line:=range strings.Split(string(b),"\n"){
    f:=strings.Fields(line); if len(f)==0{continue}; if len(f)!=2 || filepath.Base(f[1])!=f[1] {return false}
    hash,e:=fileSHA(filepath.Join(filepath.Dir(ep),f[1])); if e!=nil||hash!=f[0]{return false}
   }
  }
 }
 return true
}
var componentHTTP=&http.Client{Timeout:20*time.Minute,CheckRedirect:func(r *http.Request, via []*http.Request) error{
 h:=r.URL.Hostname()
 if len(via)>8||r.URL.Scheme!="https"||r.URL.User!=nil{return fmt.Errorf("Недопустимый адрес загрузки")}
 if h=="github.com"||h=="release-assets.githubusercontent.com"||h=="objects.githubusercontent.com"||h=="raw.githubusercontent.com"||h=="huggingface.co"||strings.HasSuffix(h,".huggingface.co")||h=="hf.co"||strings.HasSuffix(h,".hf.co"){return nil}
 return fmt.Errorf("Неожиданный сервер загрузки: %s",h)
}}
type progressWriter struct{ out io.Writer; got,total int64; last time.Time; label string; status func(string) }
func(w *progressWriter) Write(b []byte)(int,error){
 n,e:=w.out.Write(b); w.got+=int64(n)
 if time.Since(w.last)>time.Second {
  if w.total>0{w.status(fmt.Sprintf("%s: %d%% (%d МБ)",w.label,w.got*100/w.total,w.got>>20))}else{w.status(fmt.Sprintf("%s: %d МБ",w.label,w.got>>20))}
  w.last=time.Now()
 }
 return n,e
}
func downloadComponent(ctx context.Context,client *http.Client,url,dest,expected,label string,max int64,status func(string)) error {
 status(label+"…")
 req,e:=http.NewRequestWithContext(ctx,"GET",url,nil);if e!=nil{return e}
 req.Header.Set("User-Agent","StreamTools-Go")
 r,e:=client.Do(req);if e!=nil{return e};defer r.Body.Close()
 if r.StatusCode!=200{return fmt.Errorf("%s: HTTP %d",label,r.StatusCode)}
 if r.ContentLength>max{return fmt.Errorf("%s: файл слишком большой",label)}
 f,e:=os.OpenFile(dest,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return e}
 h:=sha256.New()
 w:=&progressWriter{out:io.MultiWriter(f,h),total:r.ContentLength,label:label,status:status}
 n,e:=io.Copy(w,io.LimitReader(r.Body,max+1));ce:=f.Close()
 if e!=nil||ce!=nil||n==0||n>max||(r.ContentLength>=0&&n!=r.ContentLength)||hex.EncodeToString(h.Sum(nil))!=expected {
  os.Remove(dest)
  if e!=nil{return e};if ce!=nil{return ce};return fmt.Errorf("%s: размер или SHA-256 не совпадает",label)
 }
 return nil
}
func extractWhisper(zipPath,dir string) error{
 z,e:=zip.OpenReader(zipPath);if e!=nil{return e};defer z.Close()
 var cli string
 for _,f:=range z.File{if strings.EqualFold(path.Base(f.Name),"whisper-cli.exe")&&f.Mode().IsRegular(){if cli!=""{return fmt.Errorf("Несколько Whisper CLI в архиве")};cli=f.Name}}
 if cli==""{return fmt.Errorf("whisper-cli.exe отсутствует в архиве")}
 parent:=path.Dir(cli); seen:=map[string]bool{};var total uint64
 for _,f:=range z.File{
  name:=path.Base(f.Name);low:=strings.ToLower(name)
  if path.Dir(f.Name)!=parent||!(low=="whisper-cli.exe"||strings.HasSuffix(low,".dll")){continue}
  if !f.Mode().IsRegular()||seen[low]||strings.ContainsAny(name,"\\:")||f.UncompressedSize64>32<<20{return fmt.Errorf("Недопустимый файл Whisper")}
  seen[low]=true;total+=f.UncompressedSize64;if total>64<<20{return fmt.Errorf("Архив Whisper слишком большой")}
  src,e:=f.Open();if e!=nil{return e}
  dst,e:=os.OpenFile(filepath.Join(dir,low),os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
  if e!=nil{src.Close();return e}
  n,e:=io.Copy(dst,io.LimitReader(src,int64(f.UncompressedSize64)+1));ce:=dst.Close();src.Close()
  if e!=nil{return e};if ce!=nil{return ce};if uint64(n)!=f.UncompressedSize64{return fmt.Errorf("Повреждён файл %s",name)}
 }
 if !seen["whisper-cli.exe"]||!seen["whisper.dll"]{return fmt.Errorf("В пакете не хватает Whisper CLI или DLL")}
 return nil
}
func writeComponentManifest(dir string)error{
 entries,e:=os.ReadDir(dir);if e!=nil{return e}
 var b strings.Builder
 for _,f:=range entries{
  if f.IsDir(){continue};name:=f.Name()
  if name!="whisper-cli.exe"&&name!="ggml-base-q5_1.bin"&&!strings.HasSuffix(name,".dll"){continue}
  hash,e:=fileSHA(filepath.Join(dir,name));if e!=nil{return e};fmt.Fprintf(&b,"%s  %s\n",hash,name)
 }
 return os.WriteFile(filepath.Join(dir,"checksums.sha256"),[]byte(b.String()),0600)
}
func installWhisper(ctx context.Context,root string,status func(string)) error{
 base:=filepath.Dir(managedWhisper(root));if e:=os.MkdirAll(base,0755);e!=nil{return e}
 stage,e:=os.MkdirTemp(base,".whisper-install-");if e!=nil{return e}
 cleanup:=true;defer func(){if cleanup{os.RemoveAll(stage)}}()
 payload:=filepath.Join(stage,"payload");if e=os.Mkdir(payload,0755);e!=nil{return e}
 archive:=filepath.Join(stage,"runtime.zip")
 if e=downloadComponent(ctx,componentHTTP,whisperZipURL,archive,whisperZipSHA,"Скачиваю Whisper CLI",16<<20,status);e!=nil{return e}
 status("Распаковываю Whisper и DLL…")
 if e=extractWhisper(archive,payload);e!=nil{return e}
 if e=downloadComponent(ctx,componentHTTP,whisperModelURL,filepath.Join(payload,"ggml-base-q5_1.bin"),whisperModelSHA,"Скачиваю модель речи",80<<20,status);e!=nil{return e}
 if e=os.WriteFile(filepath.Join(payload,"LICENSE-whisper.txt"),[]byte("MIT License\n\nCopyright (c) 2023-2024 The ggml authors\n\nPermission is hereby granted, free of charge, to any person obtaining a copy\nof this software and associated documentation files (the \"Software\"), to deal\nin the Software without restriction, including without limitation the rights\nto use, copy, modify, merge, publish, distribute, sublicense, and/or sell\ncopies of the Software, and to permit persons to whom the Software is\nfurnished to do so, subject to the following conditions:\n\nThe above copyright notice and this permission notice shall be included in all\ncopies or substantial portions of the Software.\n\nTHE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR\nIMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,\nFITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE\nAUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER\nLIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,\nOUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE\nSOFTWARE.\n"),0600);e!=nil{return e}
 if e=os.WriteFile(filepath.Join(payload,"LICENSE-model.txt"),[]byte("MIT License\n\nCopyright (c) 2022 OpenAI\n\nPermission is hereby granted, free of charge, to any person obtaining a copy\nof this software and associated documentation files (the \"Software\"), to deal\nin the Software without restriction, including without limitation the rights\nto use, copy, modify, merge, publish, distribute, sublicense, and/or sell\ncopies of the Software, and to permit persons to whom the Software is\nfurnished to do so, subject to the following conditions:\n\nThe above copyright notice and this permission notice shall be included in all\ncopies or substantial portions of the Software.\n\nTHE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR\nIMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,\nFITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE\nAUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER\nLIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,\nOUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE\nSOFTWARE.\n"),0600);e!=nil{return e}
 if e=writeComponentManifest(payload);e!=nil{return e}
 if e=ctx.Err();e!=nil{return e}
 status("Проверено. Заменяю компоненты…")
 dest,backup:=managedWhisper(root),filepath.Join(stage,"previous")
 hadOld:=false
 if _,e=os.Lstat(dest);e==nil{if e=os.Rename(dest,backup);e!=nil{return e};hadOld=true}else if !os.IsNotExist(e){return e}
 if e=os.Rename(payload,dest);e!=nil{
  if hadOld{if re:=os.Rename(backup,dest);re!=nil{cleanup=false;return fmt.Errorf("Не удалось восстановить старую папку: %s (%v)",backup,re)}}
  return e
 }
 return nil
}
