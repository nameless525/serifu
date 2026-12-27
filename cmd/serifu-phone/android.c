//go:build inside && android

// What app/android/java/.../Core.java calls, passed on to main.go. Java's own strings go through bytes,
// because JNI's "UTF-8" is not quite UTF-8.
#include <jni.h>
#include <stdlib.h>
#include <string.h>

#include "_cgo_export.h"

static jbyteArray bytes(JNIEnv *env, char *text) {
	jsize n = (jsize)strlen(text);
	jbyteArray out = (*env)->NewByteArray(env, n);
	if (out) (*env)->SetByteArrayRegion(env, out, 0, n, (const jbyte *)text);
	SerifuFree(text);
	return out;
}

JNIEXPORT jbyteArray JNICALL Java_app_serifu_Core_start(JNIEnv *env, jclass c, jbyteArray config) {
	jsize n = (*env)->GetArrayLength(env, config);
	char *text = malloc((size_t)n + 1);
	if (!text) return NULL;
	(*env)->GetByteArrayRegion(env, config, 0, n, (jbyte *)text);
	text[n] = 0;
	char *answer = SerifuStart(text);
	free(text);
	return bytes(env, answer);
}

JNIEXPORT jbyteArray JNICALL Java_app_serifu_Core_next(JNIEnv *env, jclass c) { return bytes(env, SerifuNext()); }

JNIEXPORT void JNICALL Java_app_serifu_Core_stop(JNIEnv *env, jclass c) { SerifuStop(); }
