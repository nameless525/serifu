package app.serifu;

/** Serifu itself: the Go library, see cmd/serifu-phone. Texts are JSON in UTF-8. */
final class Core {
	static { System.loadLibrary("serifu"); }

	/** Starts it, or makes sure that it still answers. Takes a moment. */
	static native byte[] start(byte[] config);

	/** Waits for the next thing the app should know. */
	static native byte[] next();

	/** Saves and ends it, in four seconds at most. */
	static native void stop();

	private Core() {}
}
