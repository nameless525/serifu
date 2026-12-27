package app.serifu;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.provider.DocumentsContract;
import android.provider.MediaStore;
import android.util.Log;
import android.widget.Toast;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileNotFoundException;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;

/** What can be done with a file of ours: other apps can't see it, so it has to be handed to them. */
final class Share {
	static final int COPY = 7;
	/** What is to be copied once somebody has picked the place. */
	private static File waiting;

	/** The system may end the app while somebody picks the place, so the activity keeps this for us. */
	static String waiting() { return waiting != null ? waiting.getPath() : null; }

	static void restore(String path) { if (waiting == null && path != null) waiting = new File(path); }

	static void offer(MainActivity a, File file) {
		if (Files.uri(a, file) == null || !file.isFile()) {
			say(a, "That file is no longer there.");
			return;
		}
		String[] ways = {"Open in another app", "Share", "Save a copy"};
		new AlertDialog.Builder(a, a.dialogs())
			.setTitle(file.getName())
			.setItems(ways, (d, which) -> {
				if (which == 0) send(a, Intent.ACTION_VIEW, file);
				else if (which == 1) send(a, Intent.ACTION_SEND, file);
				else copy(a, file);
			})
			.show();
	}

	private static void send(Activity a, String action, File file) {
		Uri uri = Files.uri(a, file);
		if (uri == null) return;
		String type = Files.type(file.getName());
		Intent i = new Intent(action).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
		if (action.equals(Intent.ACTION_VIEW)) i.setDataAndType(uri, type);
		else i.setType(type).putExtra(Intent.EXTRA_STREAM, uri);
		i.setClipData(ClipData.newRawUri(file.getName(), uri)); // so that the permission goes along
		try {
			a.startActivity(Intent.createChooser(i, null));
		} catch (ActivityNotFoundException e) {
			say(a, "No app here can open it.");
		}
	}

	private static void copy(Activity a, File file) {
		waiting = file;
		Intent i = new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
			.setType(Files.type(file.getName())).putExtra(Intent.EXTRA_TITLE, file.getName());
		try {
			a.startActivityForResult(i, COPY);
		} catch (ActivityNotFoundException e) {
			say(a, "There is no app for files here.");
		}
	}

	static void copyTo(Context c, Uri to) {
		File file = waiting;
		waiting = null;
		if (to == null) return;
		App app = App.of(c);
		say(app, "Saving a copy…");
		app.downloads.copying(1); // it may take a while, and nobody has to wait for it here
		new Thread(() -> {
			boolean well = file != null && Files.uri(app, file) != null && write(app.getContentResolver(), file, to);
			if (!well) remove(app.getContentResolver(), to);
			post(() -> {
				app.downloads.copying(-1);
				say(app, well ? "Copy saved." : "The copy could not be saved.");
			});
		}, "copy").start();
	}

	/** Whoever asked for the place has made an empty file there. */
	private static void remove(ContentResolver r, Uri file) {
		try {
			DocumentsContract.deleteDocument(r, file);
		} catch (FileNotFoundException | RuntimeException e) {
			Log.w(App.TAG, "remove", e);
		}
	}

	/** Puts a saved frame with the other pictures. Before Android 10 that needs a permission, so it is offered instead. */
	static void picture(MainActivity a, File file) {
		Uri ours = Files.uri(a, file);
		if (ours == null || !"pictures".equals(ours.getPathSegments().get(0)) || !file.isFile()) return;
		if (Build.VERSION.SDK_INT < 29) {
			send(a, Intent.ACTION_SEND, file);
			return;
		}
		App app = App.of(a);
		new Thread(() -> {
			ContentResolver r = app.getContentResolver();
			ContentValues v = new ContentValues();
			v.put(MediaStore.MediaColumns.DISPLAY_NAME, file.getName());
			v.put(MediaStore.MediaColumns.MIME_TYPE, Files.type(file.getName()));
			v.put(MediaStore.MediaColumns.RELATIVE_PATH, "Pictures/Serifu");
			v.put(MediaStore.MediaColumns.IS_PENDING, 1);
			Uri to = null;
			try {
				to = r.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, v);
			} catch (IllegalArgumentException | IllegalStateException e) {
				Log.w(App.TAG, "picture", e);
			}
			if (to != null && write(r, file, to)) {
				v.clear();
				v.put(MediaStore.MediaColumns.IS_PENDING, 0);
				r.update(to, v, null, null);
				file.delete();
				return;
			}
			if (to != null) r.delete(to, null, null);
			post(() -> say(app, "The picture could not be saved."));
		}, "picture").start();
	}

	private static boolean write(ContentResolver r, File from, Uri to) {
		try (InputStream in = new FileInputStream(from); OutputStream out = r.openOutputStream(to, "w")) {
			if (out == null) return false;
			App.copy(in, out);
			return true;
		} catch (IOException | SecurityException e) {
			Log.w(App.TAG, "copy", e);
			return false;
		}
	}

	private static void post(Runnable r) { new Handler(Looper.getMainLooper()).post(r); }

	static void say(Context c, String what) { Toast.makeText(c, what, Toast.LENGTH_SHORT).show(); }

	private Share() {}
}
