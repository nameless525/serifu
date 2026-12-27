package app.serifu;

import android.app.Application;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.os.Environment;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.TimeZone;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.Consumer;
import org.json.JSONException;
import org.json.JSONObject;

/** What lives as long as the process: the core, and what it has to say. */
public final class App extends Application {
	static final String TAG = "Serifu";

	/** Where the page is, or why there is none. */
	static final class Answer {
		final String url, error;
		Answer(String url, String error) { this.url = url; this.error = error; }
	}

	private final Handler main = new Handler(Looper.getMainLooper());
	/** The core starts and stops here, one after the other. */
	private final ExecutorService core = Executors.newSingleThreadExecutor((r) -> new Thread(r, "core"));
	private boolean listening;

	/** The activity in front of somebody, if there is one. Main thread only. */
	MainActivity front;
	Downloads downloads;

	static App of(Context c) { return (App) c.getApplicationContext(); }

	@Override public void onCreate() {
		super.onCreate();
		downloads = new Downloads(this);
	}

	SharedPreferences prefs() { return getSharedPreferences("app", MODE_PRIVATE); }

	boolean debuggable() { return (getApplicationInfo().flags & ApplicationInfo.FLAG_DEBUGGABLE) != 0; }

	/** Starts the core, or sees to it that it answers. The answer comes on the main thread. */
	void start(boolean demo, Consumer<Answer> then) {
		core.execute(() -> {
			Answer a;
			try {
				JSONObject r = new JSONObject(text(Core.start(bytes(config(demo)))));
				a = new Answer(r.optString("url", null), r.optString("error", null));
			} catch (IOException | JSONException | LinkageError e) {
				Log.e(TAG, "start", e);
				a = new Answer(null, String.valueOf(e.getMessage()));
			}
			if (a.url != null && !listening) {
				listening = true;
				Thread t = new Thread(this::listen, "news");
				t.setDaemon(true);
				t.start();
			}
			Answer answer = a;
			main.post(() -> then.accept(answer));
		});
	}

	private String config(boolean demo) throws IOException, JSONException {
		File videos = getExternalFilesDir(Environment.DIRECTORY_MOVIES);
		File files = getFilesDir();
		boolean tablet = getResources().getConfiguration().smallestScreenWidthDp >= 700;
		return new JSONObject()
			.put("system", "android")
			.put("state", new File(files, demo ? "demo" : "state").getPath())
			.put("tools", tools().getPath())
			.put("videos", (videos != null ? videos : new File(files, "videos")).getPath())
			.put("pictures", pictures().getPath())
			.put("temp", new File(getCacheDir(), "temp").getPath())
			.put("name", tablet ? "This tablet" : "This phone")
			.put("zone", TimeZone.getDefault().getID())
			.put("version", version().versionName)
			.put("demo", demo)
			.toString();
	}

	File pictures() { return new File(getCacheDir(), "pictures"); }

	private PackageInfo version() {
		try {
			return getPackageManager().getPackageInfo(getPackageName(), 0);
		} catch (PackageManager.NameNotFoundException e) {
			throw new IllegalStateException(e); // it is this app
		}
	}

	/** ani-cli and the licences have to be files. They are unpacked once after each install. */
	private File tools() throws IOException {
		File dir = new File(getFilesDir(), "tools");
		File done = new File(dir, "ani-cli");
		long now = version().lastUpdateTime;
		if (done.isFile() && prefs().getLong("tools", 0) == now) return dir;
		if (!dir.isDirectory() && !dir.mkdirs()) throw new IOException("There is no room for Serifu's files.");
		for (String name : new String[] {"licences.txt", "ani-cli"}) {
			File fresh = new File(dir, name + ".new");
			try (InputStream in = getAssets().open(name); OutputStream out = new FileOutputStream(fresh)) { copy(in, out); }
			if (!fresh.renameTo(new File(dir, name))) throw new IOException("There is no room for Serifu's files.");
		}
		prefs().edit().putLong("tools", now).apply();
		return dir;
	}

	private void listen() {
		for (;;) {
			try {
				JSONObject e = new JSONObject(text(Core.next()));
				main.post(() -> heard(e));
			} catch (JSONException e) {
				Log.w(TAG, "news", e);
			}
		}
	}

	private void heard(JSONObject e) {
		switch (e.optString("type")) {
			case "open": if (front != null) front.open(e.optString("target")); break;
			case "file": if (front != null) Share.offer(front, new File(e.optString("file"))); break;
			case "downloads": downloads.now(e); break;
			case "downloaded": case "undownloaded": downloads.ended(e); break;
			default: break;
		}
	}

	static void copy(InputStream in, OutputStream out) throws IOException {
		byte[] some = new byte[128 << 10];
		for (int n; (n = in.read(some)) > 0; ) out.write(some, 0, n);
	}

	static byte[] bytes(String s) { return s.getBytes(StandardCharsets.UTF_8); }
	static String text(byte[] b) { return new String(b, StandardCharsets.UTF_8); }
}
