const VOLUME_KEY = "mlab_audio_volume";
const COMPRESS_KEY = "mlab_audio_compress";
const volumeInput = document.getElementById("mlab-audio-volume");
const volumeOutput = document.getElementById("mlab-audio-level");
const compressInput = document.getElementById("mlab-audio-compress");
const AudioContext = window.AudioContext || window.webkitAudioContext;

let volume = 100;
let compress = false;
let context;
let active;

try {
  const stored = localStorage.getItem(VOLUME_KEY);
  if (stored !== null && /^[0-9]{1,3}$/.test(stored) && Number(stored) <= 100) volume = Number(stored);
  compress = localStorage.getItem(COMPRESS_KEY) === "true";
} catch {
  // Playback still works when browser storage is unavailable.
}

function savePreference(key, value) {
  try {
    localStorage.setItem(key, String(value));
  } catch {
    // Keep the preference for the current page.
  }
}

function updateVolumeLabel() {
  if (volumeOutput) volumeOutput.textContent = `${volume}%`;
}

function stopPlayback() {
  const previous = active;
  active = null;
  previous?.abort();
}

if (volumeInput) {
  volumeInput.value = String(volume);
  updateVolumeLabel();
  volumeInput.addEventListener("input", () => {
    volume = volumeInput.valueAsNumber;
    updateVolumeLabel();
    if (volume === 0) stopPlayback();
    else if (active?.gain) active.gain.gain.value = volume / 100;
    else if (active?.media) active.media.volume = volume / 100;
  });
  volumeInput.addEventListener("change", () => savePreference(VOLUME_KEY, volume));
}

if (compressInput) {
  compressInput.disabled = !AudioContext;
  compressInput.checked = Boolean(AudioContext && compress);
  compressInput.addEventListener("change", () => {
    compress = compressInput.checked;
    savePreference(COMPRESS_KEY, compress);
  });
}

async function playProcessed(url, request) {
  context ||= new AudioContext();
  // Resume on the click or keyboard gesture, before waiting for the download.
  const [response] = await Promise.all([
    fetch(url, { signal: request.signal }),
    context.resume(),
  ]);
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  const buffer = await context.decodeAudioData(await response.arrayBuffer());
  if (request.signal.aborted) return;

  const source = context.createBufferSource();
  const gain = context.createGain();
  request.gain = gain;
  source.buffer = buffer;
  gain.gain.value = volume / 100;
  const compressor = compress ? context.createDynamicsCompressor() : null;
  if (compressor) {
    compressor.threshold.value = -15;
    compressor.knee.value = 12;
    compressor.ratio.value = 3;
    source.connect(compressor);
    compressor.connect(gain);
  } else {
    source.connect(gain);
  }
  gain.connect(context.destination);

  const stop = () => source.stop();
  request.signal.addEventListener("abort", stop, { once: true });
  source.onended = () => {
    request.signal.removeEventListener("abort", stop);
    source.disconnect();
    compressor?.disconnect();
    gain.disconnect();
    if (active === request) active = null;
  };
  source.start();
}

function playMedia(media, request) {
  request.media = media;
  media.volume = volume / 100;
  media.currentTime = 0;
  return new Promise((resolve, reject) => {
    let settled = false;
    const finish = (error) => {
      if (settled) return;
      settled = true;
      media.removeEventListener("ended", done);
      media.removeEventListener("error", finish);
      request.signal.removeEventListener("abort", stop);
      delete request.media;
      if (error) reject(error);
      else resolve();
    };
    const done = () => finish();
    const stop = () => {
      media.pause();
      done();
    };
    media.addEventListener("ended", done);
    media.addEventListener("error", finish);
    request.signal.addEventListener("abort", stop, { once: true });
    media.play().catch(finish);
  });
}

// Web can try its TTS endpoint. The standalone PWA uses the device voice offline.
export async function playPronunciation(recording, text, { serverTTS = false, voiceRate } = {}) {
  stopPlayback();
  if (volume === 0) return;

  const request = new AbortController();
  active = request;
  const phrase = String(text || "").trim();
  const clips = [recording, serverTTS && phrase && `/api/v1/tts?text=${encodeURIComponent(phrase)}`];
  for (const clip of clips) {
    if (!clip) continue;
    if (AudioContext && (volume !== 100 || compress)) {
      try {
        await playProcessed(typeof clip === "string" ? clip : clip.src, request);
        return;
      } catch {
        // Native playback still works for media the Web Audio API cannot load.
      }
    }
    if (request.signal.aborted) return;
    try {
      await playMedia(typeof clip === "string" ? new Audio(clip) : clip, request);
      if (active === request) active = null;
      return;
    } catch {
      // Try the next source if this recording failed.
    }
  }

  if (request.signal.aborted) return;
  if (phrase && voiceRate && window.speechSynthesis) {
    try {
      const utterance = new SpeechSynthesisUtterance(phrase);
      utterance.lang = "zh-CN";
      utterance.rate = voiceRate;
      utterance.volume = volume / 100;
      const stop = () => window.speechSynthesis.cancel();
      const finish = () => {
        request.signal.removeEventListener("abort", stop);
        if (active === request) active = null;
      };
      request.signal.addEventListener("abort", stop, { once: true });
      utterance.onend = utterance.onerror = finish;
      window.speechSynthesis.speak(utterance);
      return;
    } catch {
      // Some devices have no usable speech synthesis voice.
    }
  }
  if (active === request) active = null;
}
