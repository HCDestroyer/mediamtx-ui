// The JNI face of the two encoders Android does not have (or not in every version): MP3 with LAME and Opus with
// libopus. Each is built into a library of its own (LAME is LGPL: libnodomp3.so can be replaced by another build of it).
// Sound comes in as interleaved 32-bit float at 48 kHz or the rate given at open; the encoders' bytes go out.
#include <jni.h>
#include <stdint.h>

#ifdef NODO_MP3
#include "lame.h"

JNIEXPORT jlong JNICALL Java_com_nodo_radio_mobile_Mp3Lib_open(JNIEnv *env, jclass c, jint rate, jint channels, jint kbps) {
  lame_t l = lame_init();
  if (!l) return 0;
  lame_set_in_samplerate(l, rate);
  lame_set_out_samplerate(l, rate);
  lame_set_num_channels(l, channels);
  lame_set_mode(l, channels == 1 ? MONO : JOINT_STEREO);
  lame_set_brate(l, kbps);
  lame_set_quality(l, 5);
  lame_set_bWriteVbrTag(l, 0);
  lame_set_write_id3tag_automatic(l, 0);
  if (lame_init_params(l) < 0) {
    lame_close(l);
    return 0;
  }
  return (jlong)(intptr_t)l;
}

JNIEXPORT jint JNICALL Java_com_nodo_radio_mobile_Mp3Lib_encode(JNIEnv *env, jclass c, jlong h, jfloatArray pcm, jint frames,
                                                               jint channels, jbyteArray out) {
  if (!h || (jlong)frames * channels > (*env)->GetArrayLength(env, pcm)) return -1;
  jint most = (*env)->GetArrayLength(env, out);
  jfloat *in = (*env)->GetFloatArrayElements(env, pcm, 0);
  jbyte *to = (*env)->GetByteArrayElements(env, out, 0);
  jint n = -1;
  if (in && to)
    n = channels == 1 ? lame_encode_buffer_ieee_float((lame_t)(intptr_t)h, in, in, frames, (unsigned char *)to, most)
                      : lame_encode_buffer_interleaved_ieee_float((lame_t)(intptr_t)h, in, frames, (unsigned char *)to, most);
  if (to) (*env)->ReleaseByteArrayElements(env, out, to, 0);
  if (in) (*env)->ReleaseFloatArrayElements(env, pcm, in, JNI_ABORT);
  return n;
}

JNIEXPORT void JNICALL Java_com_nodo_radio_mobile_Mp3Lib_close(JNIEnv *env, jclass c, jlong h) {
  if (h) lame_close((lame_t)(intptr_t)h);
}
#endif

#ifdef NODO_OPUS
#include "opus.h"

JNIEXPORT jlong JNICALL Java_com_nodo_radio_mobile_OpusLib_open(JNIEnv *env, jclass c, jint channels, jint kbps) {
  int err = 0;
  OpusEncoder *e = opus_encoder_create(48000, channels, OPUS_APPLICATION_AUDIO, &err);
  if (err != OPUS_OK || !e) return 0;
  opus_encoder_ctl(e, OPUS_SET_BITRATE(kbps * 1000));
  opus_encoder_ctl(e, OPUS_SET_COMPLEXITY(6));
  return (jlong)(intptr_t)e;
}

JNIEXPORT jint JNICALL Java_com_nodo_radio_mobile_OpusLib_skip(JNIEnv *env, jclass c, jlong h) {
  opus_int32 n = 0;
  if (h) opus_encoder_ctl((OpusEncoder *)(intptr_t)h, OPUS_GET_LOOKAHEAD(&n));
  return n;
}

JNIEXPORT jint JNICALL Java_com_nodo_radio_mobile_OpusLib_encode(JNIEnv *env, jclass c, jlong h, jfloatArray pcm, jint frames,
                                                                jint channels, jbyteArray out) {
  if (!h || (jlong)frames * channels > (*env)->GetArrayLength(env, pcm)) return -1;
  jint most = (*env)->GetArrayLength(env, out);
  jfloat *in = (*env)->GetFloatArrayElements(env, pcm, 0);
  jbyte *to = (*env)->GetByteArrayElements(env, out, 0);
  jint n = -1;
  if (in && to) n = opus_encode_float((OpusEncoder *)(intptr_t)h, in, frames, (unsigned char *)to, most);
  if (to) (*env)->ReleaseByteArrayElements(env, out, to, 0);
  if (in) (*env)->ReleaseFloatArrayElements(env, pcm, in, JNI_ABORT);
  return n;
}

JNIEXPORT void JNICALL Java_com_nodo_radio_mobile_OpusLib_close(JNIEnv *env, jclass c, jlong h) {
  if (h) opus_encoder_destroy((OpusEncoder *)(intptr_t)h);
}
#endif
