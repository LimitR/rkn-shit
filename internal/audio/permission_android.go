//go:build android

package audio

// #cgo LDFLAGS: -llog
// #include <stdint.h>
// int check_and_request_record_audio(uintptr_t jni_env, uintptr_t activity_obj);
import "C"

import (
	"log"

	"fyne.io/fyne/v2/driver"
)

// RequestMicrophonePermission requests the RECORD_AUDIO dangerous permission
// at runtime via JNI. Call once at app startup (before OpenMicrophone).
//
// The system shows a permission dialog if the user hasn't granted it yet.
// The call returns immediately — permission is granted/denied asynchronously.
// OpenMicrophone is tolerant of denial: it falls back to a silence stub.
func RequestMicrophonePermission() {
	err := driver.RunNative(func(ctx any) error {
		ac, ok := ctx.(*driver.AndroidContext)
		if !ok {
			log.Printf("audio: RequestMicrophonePermission: unexpected context type %T", ctx)
			return nil
		}
		rc := C.check_and_request_record_audio(
			C.uintptr_t(ac.Env),
			C.uintptr_t(ac.Ctx),
		)
		switch int(rc) {
		case 0:
			log.Printf("audio: RECORD_AUDIO already granted")
		case 1:
			log.Printf("audio: RECORD_AUDIO permission dialog shown — waiting for user")
		default:
			log.Printf("audio: RECORD_AUDIO permission request failed (rc=%d)", int(rc))
		}
		return nil
	})
	if err != nil {
		log.Printf("audio: RequestMicrophonePermission: RunNative: %v", err)
	}
}
