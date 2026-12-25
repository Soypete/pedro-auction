(() => {
  // Replace only the input device. All gating, detection and uploads run in the TV.
  const context = new AudioContext({ sampleRate: 16000 });
  const device = context.createMediaStreamDestination();
  navigator.mediaDevices.getUserMedia = async () => {
    await context.resume();
    return device.stream;
  };
  window.played = [];
  window.prompts = [];
  // Return actual auctioneer playback to the microphone to detect feedback loops.
  const connected = new WeakSet();
  const play = HTMLMediaElement.prototype.play;
  HTMLMediaElement.prototype.play = function() {
    if (!connected.has(this)) {
      const source = context.createMediaElementSource(this);
      // Room attenuation keeps the echo below the close-speech interrupt level.
      const echo = context.createGain();
      echo.gain.value = 0.05;
      source.connect(echo).connect(device);
      source.connect(context.destination);
      connected.add(this);
      this.addEventListener('playing', () => {
        // Static sound effects also play in the room. Only /audio carries the auctioneer.
        const path = new URL(this.currentSrc).pathname;
        if (path.startsWith('/audio/')) {
          window.played.push(path);
          if (window.auctionPrompt) window.prompts.push(path);
        }
      });
    }
    return play.call(this);
  };
  window.say = async (files, delay) => {
    await context.resume();
    const clips = await Promise.all(
      files.map(s => context.decodeAudioData(Uint8Array.from(atob(s), c => c.charCodeAt(0)).buffer))
    );
    let when = context.currentTime + delay / 1000;
    for (const clip of clips) {
      const src = context.createBufferSource();
      src.buffer = clip;
      src.connect(device);
      // Keep a short margin but remove fixture-specific leading/trailing pauses.
      const data = clip.getChannelData(0);
      const start = Math.max(0, data.findIndex(x => Math.abs(x) > 0.006) / clip.sampleRate - 0.03);
      const end = Math.min(
        clip.duration,
        data.findLastIndex(x => Math.abs(x) > 0.006) / clip.sampleRate + 0.05
      );
      src.start(when, start, end - start);
      when += end - start + 0.06;
    }
  };
})();
window.captures = [];
addEventListener('auction-speech-start', () =>
  captures.push({ time: Date.now(), echo: !!window.auctionSpeaking })
);
