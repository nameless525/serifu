package app.serifu;

import android.app.Service;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;

/** Does nothing by itself. While it runs, the system leaves the process and its downloads alone. */
public final class DownloadService extends Service {
	private static DownloadService self;
	private PowerManager.WakeLock awake;

	static boolean running() { return self != null; }

	static void end() { if (self != null) self.stop(); }

	@Override public int onStartCommand(Intent intent, int flags, int id) {
		self = this;
		Downloads d = App.of(this).downloads;
		if (Build.VERSION.SDK_INT >= 29) startForeground(Downloads.GOING, d.note(), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
		else startForeground(Downloads.GOING, d.note());
		if (!d.any()) { // it was over before the service came up
			stop();
			return START_NOT_STICKY;
		}
		if (awake == null) {
			awake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "serifu:downloads");
			awake.setReferenceCounted(false);
		}
		awake.acquire(6 * 60 * 60 * 1000L); // as long as the system lets a service like this run
		return START_NOT_STICKY;
	}

	/** Six hours a day are what Android allows (15 and later). The rest goes on when the app is opened again. */
	@Override public void onTimeout(int id, int type) { stop(); }

	private void stop() {
		stopForeground(STOP_FOREGROUND_REMOVE);
		stopSelf();
		self = null;
	}

	@Override public void onDestroy() {
		if (awake != null) awake.release();
		if (self == this) self = null;
		super.onDestroy();
	}

	@Override public IBinder onBind(Intent intent) { return null; }
}
