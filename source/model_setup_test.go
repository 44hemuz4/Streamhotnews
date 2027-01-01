package main
import("testing";"path/filepath")
func TestModelSetupGuards(t *testing.T){
 a:=&App{running:true,config:defaults()}
 if e:=a.beginModelsLocked(a.config,true);e==nil{t.Fatal("setup allowed during capture")}
 a.running=false;a.modelStatus.Busy=true
 if e:=a.beginModelsLocked(a.config,true);e==nil{t.Fatal("duplicate setup allowed")}
 c:=defaults();c.Whisper=filepath.Join(t.TempDir(),"whisper","whisper-cli.exe");c.SpeechModel=filepath.Join(filepath.Dir(c.Whisper),"ggml-base-q5_1.bin")
 if !standardSpeech(c){t.Fatal("migrated default not recognized")}
 c.SpeechModel=filepath.Join(filepath.Dir(c.Whisper),"custom.bin");if standardSpeech(c){t.Fatal("custom model treated as default")}
 if !hasOllamaModel(map[string]bool{"qwen2.5:1.5b":true},"qwen2.5:1.5b"){t.Fatal("installed model not recognized")}
}
