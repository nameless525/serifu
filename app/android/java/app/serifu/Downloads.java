package app.serifu;

import android.Manifest;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;
import android.util.Log;
import org.json.JSONObject;

/** Says how downloads get on, and keeps the app alive meanwhile through {@link DownloadService}. Copies of them count too. */
final class Downloads {
	static final int GOING = 1;
	private static final String QUIET = "downloading", DONE = "downloaded";

	private final App app;
	private final NotificationManager notes;
	private int n, copies;
	private String title = "", ep = "";
	private double pct = -1;
	private boolean held;
	private boolean asked;

	Downloads(App app) {
		this.app = app;
		notes = app.getSystemService(NotificationManager.class);
		NotificationChannel quiet = new NotificationChannel(QUIET, "Downloads under way", NotificationManager.IMPORTANCE_LOW);
		quiet.setShowBadge(false);
		notes.createNotificationChannel(quiet);
		notes.createNotificationChannel(new NotificationChannel(DONE, "Finished downloads", NotificationManager.IMPORTANCE_DEFAULT));
	}

	boolean any() { return n > 0 || copies > 0; }

	/** One more copy is being made somewhere else on the phone, or with -1 one less. */
	void copying(int more) {
		copies += more;
		changed();
	}

	void now(JSONObject e) {
		n = e.optInt("n");
		title = e.optString("title");
		ep = e.optString("ep");
		pct = e.optDouble("pct", -1);
		held = e.optBoolean("held");
		changed();
	}

	private void changed() {
		if (!any()) DownloadService.end();
		else if (DownloadService.running()) notes.notify(GOING, note());
		else begin();
	}

	/** The service can only be started while the app is in front, so coming back to it tries again. */
	void begin() {
		if (!any() || DownloadService.running() || app.front == null) return;
		if (Build.VERSION.SDK_INT >= 33 && !asked && app.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
			asked = true; // the download doesn't depend on the answer, only the notification
			app.front.requestPermissions(new String[] {Manifest.permission.POST_NOTIFICATIONS}, 0);
		}
		try {
			app.startForegroundService(new Intent(app, DownloadService.class));
		} catch (IllegalStateException e) {
			Log.w(App.TAG, "downloads go on only while the app is open", e);
		}
	}

	Notification note() {
		boolean one = n == 1;
		String what = title.isEmpty() ? "" : ep.isEmpty() ? title : title + ", episode " + ep;
		Notification.Builder b = new Notification.Builder(app, QUIET)
			.setSmallIcon(R.drawable.note)
			.setColor(app.getColor(R.color.ink))
			.setContentTitle(n == 0 ? "Saving a copy" : one ? "Downloading" : "Downloading " + n + " episodes")
			.setContentText(n == 0 ? null : held ? "Waiting for the server" : what)
			.setProgress(100, (int) pct, n == 0 || pct < 0)
			.setOngoing(true)
			.setOnlyAlertOnce(true)
			.setShowWhen(false)
			.setCategory(Notification.CATEGORY_PROGRESS)
			.setContentIntent(open());
		if (Build.VERSION.SDK_INT >= 31) b.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
		return b.build();
	}

	/** Only for somebody who is elsewhere: in the app the page says it. */
	void ended(JSONObject e) {
		if (app.front != null) return;
		boolean well = "downloaded".equals(e.optString("type"));
		String ep = e.optString("ep");
		notes.notify(e.optString("key"), 2, new Notification.Builder(app, DONE)
			.setSmallIcon(R.drawable.note)
			.setColor(app.getColor(R.color.ink))
			.setContentTitle(e.optString("title"))
			.setContentText((ep.isEmpty() ? "Download" : "Episode " + ep) + (well ? " is ready." : " could not be downloaded."))
			.setAutoCancel(true)
			.setGroup(DONE)
			.setContentIntent(open())
			.build());
	}

	private PendingIntent open() {
		Intent i = new Intent(app, MainActivity.class).setAction(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).putExtra("go", "downloads");
		return PendingIntent.getActivity(app, 0, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
	}
}
