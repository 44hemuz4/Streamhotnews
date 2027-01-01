package main
import("archive/zip";"context";"crypto/sha256";"fmt";"net/http";"net/http/httptest";"os";"path/filepath";"testing")
func TestComponentDownload(t *testing.T){
 data:=[]byte("verified");srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Write(data)}));defer srv.Close()
 p:=filepath.Join(t.TempDir(),"file");h:=fmt.Sprintf("%x",sha256.Sum256(data))
 if e:=downloadComponent(context.Background(),srv.Client(),srv.URL,p,h,"test",100,func(string){});e!=nil{t.Fatal(e)}
 if b,e:=os.ReadFile(p);e!=nil||string(b)!=string(data){t.Fatal(e)}
 bad:=p+"-bad";if e:=downloadComponent(context.Background(),srv.Client(),srv.URL,bad,"bad","test",100,func(string){});e==nil{t.Fatal("bad hash accepted")}
 if _,e:=os.Stat(bad);!os.IsNotExist(e){t.Fatal("left bad file")}
}
func TestComponentExtract(t *testing.T){
 root:=t.TempDir();p:=filepath.Join(root,"input.zip");f,e:=os.Create(p);if e!=nil{t.Fatal(e)}
 z:=zip.NewWriter(f);for _,n:=range []string{"Release/whisper-cli.exe","Release/whisper.dll","Release/ggml.dll","../../unrelated.exe"}{w,e:=z.Create(n);if e!=nil{t.Fatal(e)};w.Write([]byte("fixture"))};z.Close();f.Close()
 dest:=filepath.Join(root,"dest");os.Mkdir(dest,0755)
 if e:=extractWhisper(p,dest);e!=nil{t.Fatal(e)}
 for _,n:=range []string{"whisper-cli.exe","whisper.dll","ggml.dll"}{if !regularFile(filepath.Join(dest,n)){t.Fatal(n)}}
 if _,e:=os.Stat(filepath.Join(dest,"unrelated.exe"));!os.IsNotExist(e){t.Fatal("unexpected file")}
}
func TestManagedWhisperIsUnit(t *testing.T){
 root:=t.TempDir();dir:=managedWhisper(root);os.MkdirAll(dir,0755)
 if got:=componentPath(root,whisperExe);got!=filepath.Join(dir,"whisper-cli.exe"){t.Fatal(got)}
 if whisperReady(root,whisperExe,whisperModel){t.Fatal("accepted empty components")}
}
