//go:build inside

// One run of ffmpeg's work, for inside.go. Everything here belongs to one call of film_make.
#include <setjmp.h>
#include <stdatomic.h>
#include <stdint.h>

typedef struct {
	const char *url, *format, *offset, *safe; // NULL when nothing was said
	int own;                                  // read from film_read, not from a file
} film_source;

typedef struct {
	const char *streams, *value;
} film_choice;

typedef struct film {
	uintptr_t to; // for film_read and film_write
	int level, stats, over;

	film_source *in;
	const char *out, *format; // out is NULL when there is none
	int own;                  // written to film_write
	const char **maps;
	film_choice *codecs, *tags, *muxing;
	int ins, map_count, codec_count, tag_count, muxing_count;
	int no_video, no_sound, no_text, no_data;

	atomic_int stop;

	// for messages
	jmp_buf broken;
	int fresh, repeated;
	char before[1024];
} film;

enum { FILM_OUT = 1, FILM_ERRS = 2 };

// These two are Go's. They return less than nothing when it went wrong, and film_read 0 at the end.
extern int film_read(uintptr_t to, uint8_t *b, int n);
extern int film_write(uintptr_t to, int where, uint8_t *b, int n);

// film_make does the work, and returns less than nothing when it failed.
int film_make(film *f);

// film_stop ends it soon, from any thread.
void film_stop(film *f);

const char *film_version(void);
int film_reads(const char *format);
