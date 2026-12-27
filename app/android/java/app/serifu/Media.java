package app.serifu;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.media.AudioManager;
import android.media.MediaMetadata;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.os.Handler;
import android.os.Looper;
import android.webkit.CookieManager;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import org.json.JSONObject;

/** What plays, for headphones, watches and the small window. The page says it, and does what they ask for. */
final class Media {
	/** The page. */
	interface Page {
		void run(String name);
		void seek(double seconds);
	}

	private static final long USUAL = PlaybackState.ACTION_PLAY | PlaybackState.ACTION_PAUSE | PlaybackState.ACTION_PLAY_PAUSE
		| PlaybackState.ACTION_SEEK_TO | PlaybackState.ACTION_FAST_FORWARD | PlaybackState.ACTION_REWIND;

	private final Context context;
	private final Page page;
	private final Handler main = new Handler(Looper.getMainLooper());
	private MediaSession session;
	private boolean playing;
	private String what = "", art = "";
	private Bitmap picture;

	private boolean listening;
	/** Somebody pulled out the headphones. The room shouldn't hear the rest. */
	private final BroadcastReceiver unplugged = new BroadcastReceiver() {
		@Override public void onReceive(Context c, Intent i) { page.run("pause"); }
	};

	Media(Context context, Page page) { this.context = context; this.page = page; }

	/** The {@code now} message, spec section 17. */
	void now(JSONObject m) {
		if (m.isNull("show")) {
			close();
			return;
		}
		if (session == null) open();
		playing = m.optBoolean("playing");
		listen(playing);
		String show = m.optString("show"), title = m.optString("title"), cover = m.isNull("art") ? "" : m.optString("art");
		long dur = (long) (m.optDouble("dur", 0) * 1000);
		if (!cover.equals(art)) {
			art = cover;
			picture = null;
			if (!cover.isEmpty()) new Thread(() -> load(cover), "art").start();
		}
		String now = show + "\n" + title + "\n" + dur + "\n" + (picture != null);
		if (!now.equals(what)) {
			what = now;
			MediaMetadata.Builder b = new MediaMetadata.Builder()
				.putString(MediaMetadata.METADATA_KEY_TITLE, title)
				.putString(MediaMetadata.METADATA_KEY_ARTIST, show)
				.putLong(MediaMetadata.METADATA_KEY_DURATION, dur > 0 ? dur : -1);
			if (picture != null) b.putBitmap(MediaMetadata.METADATA_KEY_ART, picture);
			session.setMetadata(b.build());
		}
		long can = USUAL;
		if (m.optBoolean("next")) can |= PlaybackState.ACTION_SKIP_TO_NEXT;
		if (m.optBoolean("prev")) can |= PlaybackState.ACTION_SKIP_TO_PREVIOUS;
		session.setPlaybackState(new PlaybackState.Builder()
			.setActions(can)
			.setState(playing ? PlaybackState.STATE_PLAYING : PlaybackState.STATE_PAUSED, (long) (m.optDouble("pos", 0) * 1000),
				playing ? (float) m.optDouble("rate", 1) : 0)
			.build());
		last = m;
	}
	private JSONObject last;

	private void open() {
		session = new MediaSession(context, "Serifu");
		session.setCallback(new MediaSession.Callback() {
			@Override public void onPlay() { page.run("resume"); }
			@Override public void onPause() { page.run("pause"); }
			@Override public void onStop() { page.run("pause"); }
			@Override public void onSkipToNext() { page.run("next-episode"); }
			@Override public void onSkipToPrevious() { page.run("previous-episode"); }
			@Override public void onFastForward() { page.run("forward-10"); }
			@Override public void onRewind() { page.run("back-10"); }
			@Override public void onSeekTo(long ms) { page.seek(ms / 1000.0); }
		}, main);
		session.setActive(true);
	}

	void close() {
		playing = false;
		listen(false);
		last = null;
		what = art = "";
		picture = null;
		if (session != null) session.release();
		session = null;
	}

	private void listen(boolean on) {
		if (on == listening) return;
		listening = on;
		if (on) context.registerReceiver(unplugged, new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY));
		else context.unregisterReceiver(unplugged);
	}

	private void load(String address) {
		Bitmap b = null;
		HttpURLConnection c = null;
		try {
			c = (HttpURLConnection) new URL(address).openConnection();
			c.setConnectTimeout(8000);
			c.setReadTimeout(8000);
			if ("127.0.0.1".equals(c.getURL().getHost())) c.setRequestProperty("Cookie", CookieManager.getInstance().getCookie(address));
			try (InputStream in = c.getInputStream()) { b = BitmapFactory.decodeStream(in); }
		} catch (IOException e) { /* then without */
		} finally {
			if (c != null) c.disconnect();
		}
		if (b == null) return;
		float most = 640f / Math.max(b.getWidth(), b.getHeight());
		Bitmap small = most < 1 ? Bitmap.createScaledBitmap(b, Math.round(b.getWidth() * most), Math.round(b.getHeight() * most), true) : b;
		main.post(() -> {
			if (session == null || !address.equals(art)) return;
			picture = small;
			if (last != null) now(last);
		});
	}
}
