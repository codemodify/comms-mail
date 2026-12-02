package mailcore

// Version is comms-mail's, the same for its programs (comms-maild, the
// window, the demo): what their -version prints and the windows show. A
// release may set it with
// -ldflags "-X github.com/codemodify/comms-mail/mailcore.Version=...".
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION
