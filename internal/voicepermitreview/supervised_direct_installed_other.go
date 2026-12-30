//go:build !linux

package voicepermitreview
import "context"
type DirectInstalledFiles struct{}
func OpenDirectInstalledFiles(string)(*DirectInstalledFiles,error){return nil,ErrReviewTransport}
func(*DirectInstalledFiles)Close(){}
func(*DirectInstalledFiles)Read(context.Context,string,bool,int64)([]byte,error){return nil,ErrReviewTransport}
func(*DirectInstalledFiles)JSON(context.Context,string,any)error{return ErrReviewTransport}
