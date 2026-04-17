// permission_android.c — runtime RECORD_AUDIO permission request via JNI.
// Called once at app startup; shows the system permission dialog if not yet granted.
//
// Build: android only (via CGo in permission_android.go).

#include <jni.h>
#include <stdint.h>
#include <android/log.h>

#define LOG_TAG "rknshit-perm"
#define LOGI(...) __android_log_print(ANDROID_LOG_INFO,  LOG_TAG, __VA_ARGS__)
#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__)

/*
 * check_and_request_record_audio
 *
 *   jni_env  — JNIEnv* cast to uintptr_t (from fyne driver.AndroidContext.Env)
 *   activity — jobject cast to uintptr_t (from fyne driver.AndroidContext.Ctx)
 *
 * Returns:
 *   0  — permission already granted
 *   1  — permission dialog shown (request in flight)
 *  -1  — JNI error
 */
int check_and_request_record_audio(uintptr_t jni_env, uintptr_t activity_obj) {
    JNIEnv  *env      = (JNIEnv *)jni_env;
    jobject  activity = (jobject)activity_obj;

    /* ── 1. Get Activity class ─────────────────────────────────────────────── */
    jclass actClass = (*env)->GetObjectClass(env, activity);
    if (!actClass) {
        LOGE("check_and_request_record_audio: GetObjectClass failed");
        return -1;
    }

    /* ── 2. checkSelfPermission(String) → int ─────────────────────────────── */
    jmethodID checkPerm = (*env)->GetMethodID(env, actClass,
        "checkSelfPermission", "(Ljava/lang/String;)I");
    if (!checkPerm) {
        LOGE("check_and_request_record_audio: checkSelfPermission not found (API<23?)");
        (*env)->DeleteLocalRef(env, actClass);
        return -1;
    }

    jstring permName = (*env)->NewStringUTF(env, "android.permission.RECORD_AUDIO");
    jint status = (*env)->CallIntMethod(env, activity, checkPerm, permName);

    if (status == 0) {
        /* PERMISSION_GRANTED */
        LOGI("RECORD_AUDIO already granted");
        (*env)->DeleteLocalRef(env, permName);
        (*env)->DeleteLocalRef(env, actClass);
        return 0;
    }

    /* ── 3. requestPermissions(String[], int) → void ──────────────────────── */
    LOGI("RECORD_AUDIO not granted — requesting");

    jmethodID reqPerm = (*env)->GetMethodID(env, actClass,
        "requestPermissions", "([Ljava/lang/String;I)V");
    if (!reqPerm) {
        LOGE("check_and_request_record_audio: requestPermissions not found");
        (*env)->DeleteLocalRef(env, permName);
        (*env)->DeleteLocalRef(env, actClass);
        return -1;
    }

    jclass strClass  = (*env)->FindClass(env, "java/lang/String");
    jobjectArray arr = (*env)->NewObjectArray(env, 1, strClass, permName);

    (*env)->CallVoidMethod(env, activity, reqPerm, arr, 1 /* requestCode */);

    (*env)->DeleteLocalRef(env, arr);
    (*env)->DeleteLocalRef(env, strClass);
    (*env)->DeleteLocalRef(env, permName);
    (*env)->DeleteLocalRef(env, actClass);
    return 1;
}
