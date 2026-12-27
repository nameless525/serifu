package app.serifu;

import android.app.Activity;
import android.app.PictureInPictureParams;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageInfo;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.Rect;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.util.Log;
import android.util.Rational;
import android.view.DisplayCutout;
import android.view.Gravity;
import android.view.OrientationEventListener;
import android.view.View;
import android.view.ViewTreeObserver;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.webkit.ConsoleMessage;
import android.webkit.JavascriptInterface;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.io.File;
import java.util.Locale;
import org.json.JSONException;
import org.json.JSONObject;

/** The window: Serifu's page, and what only the system can do for it. See docs/SPEC.md, section 17. */
public final class MainActivity extends Activity implements Media.Page {
	/** The page's colours need this Chromium. */
	private static final int OLDEST = 119;

	private App app;
	private Media media;
	private FrameLayout root;
	private WebView web;
	private View trouble;

	private String url;             // where the page starts, with the key
	private String wanted = "/";    // the page to open first
	private boolean shown;          // there is something to look at
	private boolean oldIsFine;      // somebody wants to try with an old web view

	private boolean dark, over;
	private boolean player, controls, playing, wide;
	private boolean small;
	private OrientationEventListener upright;
	/** What lies over the page: top, right, bottom and left, in the page's pixels. */
	private volatile String edges = "0 0 0 0";

	@Override protected void onCreate(Bundle was) {
		super.onCreate(was);
		app = App.of(this);
		media = new Media(app, this);
		upright = new OrientationEventListener(this) {
			@Override public void onOrientationChanged(int degrees) { if (degrees != ORIENTATION_UNKNOWN) free(); }
		};
		dark = (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES;

		root = new FrameLayout(this);
		root.setBackgroundColor(app.prefs().getInt("room", getColor(R.color.room)));
		root.setOnApplyWindowInsetsListener(this::fit);
		setContentView(root);
		if (Build.VERSION.SDK_INT >= 28) {
			WindowManager.LayoutParams p = getWindow().getAttributes();
			p.layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
			getWindow().setAttributes(p);
		}
		if (Build.VERSION.SDK_INT >= 30) getWindow().setDecorFitsSystemWindows(false);
		if (Build.VERSION.SDK_INT >= 29) getWindow().setNavigationBarContrastEnforced(false);
		dark = app.prefs().getBoolean("dark", dark);
		bars();

		if (Build.VERSION.SDK_INT >= 33) getOnBackInvokedDispatcher().registerOnBackInvokedCallback(0, this::back);
		// The system's first picture stays until there is a page. Not for ever: something could be wrong.
		root.getViewTreeObserver().addOnPreDrawListener(new ViewTreeObserver.OnPreDrawListener() {
			@Override public boolean onPreDraw() {
				if (shown) root.getViewTreeObserver().removeOnPreDrawListener(this);
				return shown;
			}
		});
		root.postDelayed(() -> shown = true, 4000);

		// The player isn't a place to come back to by itself: it would start to play.
		String at = was != null ? was.getString("at", "/") : "/";
		wanted = at.startsWith("/watch/") ? "/" : at;
		if (was == null) goTo(getIntent()); // else it is the old one again
		else Share.restore(was.getString("copy"));
	}

	@Override protected void onNewIntent(Intent i) {
		super.onNewIntent(i);
		goTo(i);
	}

	/** From a notification. */
	private void goTo(Intent i) {
		if (!"downloads".equals(i.getStringExtra("go"))) return;
		i.removeExtra("go");
		if (url == null) wanted = "/downloads";
		else run("downloads");
	}

	@Override protected void onStart() {
		super.onStart();
		app.front = this;
		if (web != null) web.onResume();
		connect();
		app.downloads.begin();
	}

	@Override protected void onStop() {
		if (app.front == this) app.front = null;
		free();
		if (web != null) {
			run("pause"); // the small window was closed, or the screen went off
			tellPage("window.serifuLeave&&serifuLeave()");
			web.onPause();
		}
		super.onStop();
	}

	@Override protected void onDestroy() {
		media.close();
		drop();
		super.onDestroy();
	}

	@Override protected void onSaveInstanceState(Bundle out) {
		super.onSaveInstanceState(out);
		out.putString("at", path());
		out.putString("copy", Share.waiting());
	}

	private String path() {
		String u = web != null ? web.getUrl() : null;
		if (u == null || !ours(Uri.parse(u))) return wanted;
		Uri at = Uri.parse(u);
		if (at.getQueryParameter("key") != null) return wanted; // still on its way there, and the next process has another key
		return at.getEncodedPath() + (at.getEncodedQuery() != null ? "?" + at.getEncodedQuery() : "");
	}

	/* ---------- the core and its page ---------- */

	private void connect() {
		boolean demo = app.debuggable() && getIntent().hasExtra("demo");
		app.start(demo, (a) -> {
			if (isDestroyed()) return;
			if (a.url == null) {
				trouble("Serifu could not start.", a.error, "Try again", this::connect);
				return;
			}
			boolean same = a.url.equals(url);
			url = a.url;
			if (web == null || !same) load();
		});
	}

	private void load() {
		if (tooOld()) return;
		wanted = web != null ? path() : wanted;
		if (web == null) {
			try {
				web = page();
			} catch (RuntimeException e) { // there is none, or it is being updated
				Log.e(App.TAG, "web view", e);
				trouble("Serifu needs Android System WebView.", "Install or enable it in the Play Store, then try again.", "Try again", this::load);
				return;
			}
			root.addView(web, 0, new FrameLayout.LayoutParams(-1, -1));
		}
		calm();
		web.loadUrl(address(wanted));
	}

	/** The key opens any page, not only the first. */
	private String address(String path) {
		Uri u = Uri.parse(url);
		return u.getScheme() + "://" + u.getEncodedAuthority() + path + (path.contains("?") ? "&" : "?") + u.getEncodedQuery();
	}

	private boolean ours(Uri u) {
		if (url == null) return false;
		Uri home = Uri.parse(url);
		return "http".equals(u.getScheme()) && home.getEncodedAuthority().equals(u.getEncodedAuthority());
	}

	private boolean tooOld() {
		if (oldIsFine || web != null) return false;
		PackageInfo p = WebView.getCurrentWebViewPackage();
		if (p == null || p.versionName == null) return false;
		try {
			if (Integer.parseInt(p.versionName.split("\\.")[0]) >= OLDEST) return false;
		} catch (NumberFormatException e) {
			return false; // some makers count in their own way
		}
		trouble("Android System WebView is too old.", "Serifu needs version " + OLDEST + " or newer. This phone has " + p.versionName + ". Update it in the Play Store.",
			"Open anyway", () -> { oldIsFine = true; load(); });
		return true;
	}

	private WebView page() {
		WebView.setWebContentsDebuggingEnabled(app.debuggable());
		WebView w = new WebView(this);
		w.setBackgroundColor(Color.TRANSPARENT); // the room behind it has the right colour already
		WebSettings s = w.getSettings();
		s.setJavaScriptEnabled(true); // only ever our own page, see below
		s.setDomStorageEnabled(true);
		s.setMediaPlaybackRequiresUserGesture(false);
		s.setAllowFileAccess(false);
		s.setAllowContentAccess(false);
		s.setSupportZoom(false);
		s.setTextZoom(Math.min(s.getTextZoom(), 130)); // larger letters, as set in the system, but not beyond what fits
		w.addJavascriptInterface(new Object() {
			@JavascriptInterface public void post(String message) { root.post(() -> said(message)); }
			@JavascriptInterface public String edges() { return edges; }
		}, "serifuApp");
		w.setWebChromeClient(new WebChromeClient() {
			@Override public boolean onConsoleMessage(ConsoleMessage m) {
				if (app.debuggable()) Log.d(App.TAG, "page: " + m.message() + " (" + m.sourceId() + ":" + m.lineNumber() + ")");
				return true;
			}
		});
		w.setWebViewClient(new WebViewClient() {
			@Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
				if (ours(r.getUrl())) return false;
				open(r.getUrl().toString());
				return true;
			}
			@Override public void onPageCommitVisible(WebView v, String u) { shown = true; }
			@Override public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
				if (r.isForMainFrame()) trouble("Serifu does not answer.", null, "Try again", () -> { url = null; connect(); });
			}
			@Override public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) {
				Log.w(App.TAG, "the page ended, crashed: " + d.didCrash());
				if (v != web) return true;
				wanted = path();
				drop();
				closed();
				if (app.front == MainActivity.this) load();
				else url = null; // next time
				return true;
			}
		});
		return w;
	}

	private void drop() {
		if (web == null) return;
		root.removeView(web);
		web.destroy();
		web = null;
	}

	private void tellPage(String js) { if (web != null) web.evaluateJavascript(js, null); }

	private void event(String name, Object detail) {
		String d = detail instanceof String ? JSONObject.quote((String) detail) : String.valueOf(detail);
		tellPage("dispatchEvent(new CustomEvent(" + JSONObject.quote(name) + ",{detail:" + d + "}))");
	}

	@Override public void run(String name) { event("serifu:do", name); }
	@Override public void seek(double seconds) { event("serifu:seek", seconds); }

	/** Any app can ask the page's address of the system, but only http and https leave from here. */
	void open(String target) {
		Uri u = Uri.parse(target);
		if (!"https".equals(u.getScheme()) && !"http".equals(u.getScheme())) return;
		try {
			startActivity(new Intent(Intent.ACTION_VIEW, u).addCategory(Intent.CATEGORY_BROWSABLE));
		} catch (ActivityNotFoundException e) {
			Share.say(this, "There is no browser here.");
		}
	}

	/* ---------- what the page says ---------- */

	private void said(String message) {
		try {
			JSONObject m = new JSONObject(message);
			switch (m.optString("type")) {
				case "room": room(m.optString("bg"), m.optBoolean("dark"), m.optBoolean("over")); break;
				case "player":
					if (m.optBoolean("open")) {
						player = true;
						playing = m.optBoolean("playing");
						controls = m.optBoolean("controls");
						stage();
					} else closed();
					break;
				case "now": media.now(m); break;
				case "turn": turn(m.optBoolean("wide")); break;
				case "pip": shrink(); break;
				case "picture": Share.picture(this, new File(m.optString("file"))); break;
				default: break;
			}
		} catch (JSONException e) {
			Log.w(App.TAG, "message", e);
		}
	}

	private void room(String bg, boolean dark, boolean over) {
		int c;
		try { c = Color.parseColor(bg); } catch (IllegalArgumentException e) { return; }
		this.dark = dark;
		this.over = over;
		if (!player) root.setBackgroundColor(c);
		app.prefs().edit().putInt("room", c).putBoolean("dark", dark).apply();
		if (Build.VERSION.SDK_INT >= 31) getSplashScreen().setSplashScreenTheme(dark ? R.style.Dark : R.style.Light);
		bars();
	}

	private void closed() {
		player = controls = playing = false;
		if (wide) turn(false);
		media.close();
		root.setBackgroundColor(app.prefs().getInt("room", getColor(R.color.room)));
		stage();
	}

	/** Everything that depends on whether something plays. */
	private void stage() {
		if (player) root.setBackgroundColor(Color.BLACK);
		if (playing) getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
		else getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
		bars();
		root.requestApplyInsets();
		if (Build.VERSION.SDK_INT >= 31) setPictureInPictureParams(params());
	}

	private void turn(boolean on) {
		boolean was = wide;
		wide = on && player;
		if (wide) {
			upright.disable();
			setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE);
		} else if (was) {
			// On a table or in bed the sensor doesn't know how the phone is held, and the system would leave the
			// page on its side. So it is turned back first, and goes by the sensor once that is sure again.
			setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_PORTRAIT);
			if (upright.canDetectOrientation()) upright.enable();
			else root.postDelayed(this::free, 1000);
		}
		event("serifu:turned", wide);
	}

	private void free() {
		upright.disable();
		if (!wide) setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
	}

	/* ---------- the edges ---------- */

	@SuppressWarnings("deprecation")
	private void bars() {
		boolean light = !dark && !player, top = light && !over;
		if (Build.VERSION.SDK_INT >= 30) {
			WindowInsetsController c = getWindow().getInsetsController();
			if (c == null) return;
			int above = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS, below = WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
			c.setSystemBarsAppearance((top ? above : 0) | (light ? below : 0), above | below);
			c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
			if (player) c.hide(WindowInsets.Type.systemBars());
			else c.show(WindowInsets.Type.systemBars());
			return;
		}
		int f = View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION;
		if (top) f |= View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR;
		if (light) f |= View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
		if (player) f |= View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY;
		root.setSystemUiVisibility(f);
	}

	/** The page has the whole window and is told what lies over its edges. Only the keyboard makes it smaller. */
	@SuppressWarnings("deprecation")
	private WindowInsets fit(View v, WindowInsets in) {
		int l, t, r, b, keys;
		if (Build.VERSION.SDK_INT >= 30) {
			Insets i = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
			l = i.left;
			t = i.top;
			r = i.right;
			b = i.bottom;
			keys = in.getInsets(WindowInsets.Type.ime()).bottom;
		} else {
			l = in.getSystemWindowInsetLeft();
			t = in.getSystemWindowInsetTop();
			r = in.getSystemWindowInsetRight();
			b = in.getSystemWindowInsetBottom();
			keys = b > in.getStableInsetBottom() ? b : 0;
			DisplayCutout c = Build.VERSION.SDK_INT >= 28 ? in.getDisplayCutout() : null;
			if (c != null) {
				l = Math.max(l, c.getSafeInsetLeft());
				t = Math.max(t, c.getSafeInsetTop());
				r = Math.max(r, c.getSafeInsetRight());
				b = Math.max(b, c.getSafeInsetBottom());
			}
		}
		root.setPadding(0, 0, 0, keys);
		float d = getResources().getDisplayMetrics().density;
		String now = String.format(Locale.ROOT, "%.2f %.2f %.2f %.2f", t / d, r / d, keys > 0 ? 0 : b / d, l / d);
		if (!now.equals(edges)) {
			edges = now;
			event("serifu:edges", now);
		}
		return Build.VERSION.SDK_INT >= 30 ? WindowInsets.CONSUMED : in.consumeSystemWindowInsets();
	}

	@Override public void onConfigurationChanged(Configuration c) {
		super.onConfigurationChanged(c);
		if (player && Build.VERSION.SDK_INT >= 31) root.post(() -> setPictureInPictureParams(params()));
	}

	/* ---------- the small window ---------- */

	private PictureInPictureParams params() {
		// The picture is 16:9 in the middle of the page. From there it shrinks.
		int w = root.getWidth(), h = root.getHeight();
		Rect r = new Rect();
		root.getGlobalVisibleRect(r);
		int pw = Math.min(w, h * 16 / 9), ph = pw * 9 / 16;
		r.offset((w - pw) / 2, (h - ph) / 2);
		r.right = r.left + pw;
		r.bottom = r.top + ph;
		PictureInPictureParams.Builder b = new PictureInPictureParams.Builder().setAspectRatio(new Rational(16, 9));
		if (pw > 0 && !small) b.setSourceRectHint(r);
		if (Build.VERSION.SDK_INT >= 31) b.setAutoEnterEnabled(player && playing).setSeamlessResizeEnabled(true);
		return b.build();
	}

	private void shrink() {
		if (!player || !getPackageManager().hasSystemFeature("android.software.picture_in_picture")) return;
		try {
			if (!enterPictureInPictureMode(params())) Share.say(this, "Small windows are turned off for Serifu in the system's settings.");
		} catch (IllegalStateException e) {
			Log.w(App.TAG, "small window", e);
		}
	}

	/** Newer systems do it by themselves, see params. */
	@Override protected void onUserLeaveHint() {
		super.onUserLeaveHint();
		if (Build.VERSION.SDK_INT < 31 && player && playing) shrink();
	}

	@Override public void onPictureInPictureModeChanged(boolean on, Configuration c) {
		super.onPictureInPictureModeChanged(on, c);
		small = on;
		event("serifu:small", on);
	}

	/* ---------- back ---------- */

	@Override public void onBackPressed() { back(); }

	private void back() {
		if (web == null || trouble != null) {
			moveTaskToBack(true);
			return;
		}
		web.evaluateJavascript("!!(window.serifuBack&&serifuBack())", (done) -> { if (!"true".equals(done)) moveTaskToBack(true); });
	}

	/* ---------- when something is wrong ---------- */

	int dialogs() { return dark ? android.R.style.Theme_DeviceDefault_Dialog_Alert : android.R.style.Theme_DeviceDefault_Light_Dialog_Alert; }

	private void trouble(String what, String why, String button, Runnable then) {
		calm();
		shown = true;
		if (web != null) web.setVisibility(View.INVISIBLE);
		int ink = dark ? 0xffecebe7 : 0xff1c1b19, gap = Math.round(24 * getResources().getDisplayMetrics().density);
		LinearLayout l = new LinearLayout(this);
		l.setOrientation(LinearLayout.VERTICAL);
		l.setGravity(Gravity.CENTER);
		l.setPadding(gap, gap, gap, gap);
		TextView head = new TextView(this);
		head.setText(what);
		head.setTextSize(20);
		head.setTextColor(ink);
		head.setGravity(Gravity.CENTER);
		l.addView(head);
		if (why != null && !why.isEmpty()) {
			TextView more = new TextView(this);
			more.setText(why);
			more.setTextSize(15);
			more.setTextColor(ink);
			more.setAlpha(0.75f);
			more.setGravity(Gravity.CENTER);
			more.setPadding(0, gap / 3, 0, 0);
			l.addView(more);
		}
		Button again = new Button(this);
		again.setText(button);
		again.setAllCaps(false);
		again.setOnClickListener((v) -> { calm(); then.run(); });
		LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(-2, -2);
		p.topMargin = gap;
		l.addView(again, p);
		trouble = l;
		root.addView(l, new FrameLayout.LayoutParams(-1, -1));
	}

	private void calm() {
		if (trouble != null) root.removeView(trouble);
		trouble = null;
		if (web != null) web.setVisibility(View.VISIBLE);
	}

	@Override protected void onActivityResult(int what, int result, Intent data) {
		super.onActivityResult(what, result, data);
		if (what == Share.COPY) Share.copyTo(this, result == RESULT_OK && data != null ? data.getData() : null);
	}
}
