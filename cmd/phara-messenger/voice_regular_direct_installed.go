package main
import("context";"phara/internal/messenger")

type regularDirectProvider func(context.Context,*messenger.Server)error
func regularDirectRequested(getenv func(string)string)bool{return getenv!=nil&&getenv("PHARA_VOICE_REGULAR_DIRECT_REQUESTED")=="true"&&voiceStartupSelection(getenv("PHARA_VOICE_ENABLED"),getenv("PHARA_VOICE_CANARY_REQUESTED"))==voiceStartupOff&&(getenv("PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED")==""||getenv("PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED")=="false")}
func installedRegularDirectProvider(getenv func(string)string)regularDirectProvider{if !regularDirectRequested(getenv){return nil};return readInstalledRegularDirectProvider()}
func configureVoiceStartupWithRegular(ctx context.Context,s *messenger.Server,getenv func(string)string,strict messenger.VoiceCanaryStartupProvider,direct messenger.VoiceDirectStartupProvider,regular regularDirectProvider)string{
 if getenv==nil||s==nil||s.Voice!=nil||s.VoiceMedia!=nil{return "configuration-invalid"};switch getenv("PHARA_VOICE_REGULAR_DIRECT_REQUESTED"){case "","false":return configureVoiceStartupWithDirect(ctx,s,getenv,strict,direct);case "true":if !regularDirectRequested(getenv){return "configuration-invalid"};if regular==nil{return "regular-direct-unavailable"};if regular(ctx,s)!=nil{return "regular-direct-validation-failed"};return "regular-direct-ready";default:return "configuration-invalid"}
}
