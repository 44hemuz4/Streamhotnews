package main
import("testing";"path/filepath";"os")
func TestGoReleaseChannels(t *testing.T){
 repo,name:="Example","Example.exe"
 makeR:=func(tag string,pre bool)GoRelease{return GoRelease{Tag:tag,Pre:pre,Assets:[]GoReleaseAsset{{Name:name,URL:"https://github.com/44hemuz4/"+repo+"/releases/download/"+tag+"/"+name,Digest:"sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",Size:100}}}}
 stable:=makeR("v3.0.0",false);beta:=makeR("v3.1.0-beta.2",true);older:=makeR("v3.1.0-beta.1",true);bad:=makeR("v9.0.0",false);bad.Assets[0].URL="https://evil.example/Example.exe"
 for channel,want:=range map[string]string{"stable":stable.Tag,"beta":beta.Tag}{got,ok:=goSelect([]GoRelease{older,bad,beta,stable},repo,name,channel);if !ok||got.Tag!=want{t.Fatalf("%s: %v",channel,got)}}
 if _,ok:=goSelect([]GoRelease{bad},repo,name,"stable");ok{t.Fatal("untrusted asset accepted")}
 var u GoUpdater;root:=t.TempDir();os.WriteFile(filepath.Join(root,"update-channel.txt"),[]byte("beta"),0600);if u.snapshot(root).Channel!="beta"{t.Fatal("channel not restored")}
}
