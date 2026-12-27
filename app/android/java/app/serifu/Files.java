package app.serifu;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.Environment;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import android.webkit.MimeTypeMap;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.IOException;
import java.util.List;

/**
 * Lends a download or a saved picture to the app that somebody picks for it. Other apps can't reach it by
 * themselves, only with an address that this app granted them, and only for reading.
 */
public final class Files extends ContentProvider {
	private static final String VIDEOS = "videos", PICTURES = "pictures";

	private static File root(Context c, String name) throws IOException {
		if (name.equals(PICTURES)) return App.of(c).pictures().getCanonicalFile();
		File videos = c.getExternalFilesDir(Environment.DIRECTORY_MOVIES);
		return (videos != null ? videos : new File(c.getFilesDir(), "videos")).getCanonicalFile();
	}

	/** The address of a file, or null for one that isn't in the folders for this. */
	static Uri uri(Context c, File file) {
		try {
			String path = file.getCanonicalPath();
			for (String name : List.of(VIDEOS, PICTURES)) {
				String root = root(c, name).getPath() + "/";
				if (!path.startsWith(root)) continue;
				Uri.Builder b = new Uri.Builder().scheme("content").authority("app.serifu.files").appendPath(name);
				for (String part : path.substring(root.length()).split("/")) b.appendPath(part);
				return b.build();
			}
		} catch (IOException e) { /* not there */ }
		return null;
	}

	private File file(Uri uri) throws FileNotFoundException {
		List<String> parts = uri.getPathSegments();
		try {
			if (parts.size() >= 2 && (parts.get(0).equals(VIDEOS) || parts.get(0).equals(PICTURES))) {
				File root = root(getContext(), parts.get(0));
				File f = new File(root, String.join("/", parts.subList(1, parts.size()))).getCanonicalFile();
				if (f.getPath().startsWith(root.getPath() + "/") && f.isFile()) return f;
			}
		} catch (IOException e) { /* not there */ }
		throw new FileNotFoundException(uri.toString());
	}

	static String type(String name) {
		String end = name.substring(name.lastIndexOf('.') + 1).toLowerCase(java.util.Locale.ROOT);
		String type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(end);
		return type != null ? type : "application/octet-stream";
	}

	@Override public boolean onCreate() { return true; }

	@Override public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
		if (!mode.equals("r")) throw new FileNotFoundException("only for reading");
		return ParcelFileDescriptor.open(file(uri), ParcelFileDescriptor.MODE_READ_ONLY);
	}

	@Override public String getType(Uri uri) { return type(String.valueOf(uri.getLastPathSegment())); }

	@Override public Cursor query(Uri uri, String[] columns, String where, String[] args, String order) {
		File f;
		try { f = file(uri); } catch (FileNotFoundException e) { return null; }
		String[] names = columns != null ? columns : new String[] {OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE};
		Object[] row = new Object[names.length];
		for (int i = 0; i < names.length; i++) {
			if (names[i].equals(OpenableColumns.DISPLAY_NAME)) row[i] = f.getName();
			else if (names[i].equals(OpenableColumns.SIZE)) row[i] = f.length();
		}
		MatrixCursor c = new MatrixCursor(names, 1);
		c.addRow(row);
		return c;
	}

	@Override public Uri insert(Uri uri, ContentValues values) { throw new UnsupportedOperationException(); }
	@Override public int delete(Uri uri, String where, String[] args) { throw new UnsupportedOperationException(); }
	@Override public int update(Uri uri, ContentValues values, String where, String[] args) { throw new UnsupportedOperationException(); }
}
