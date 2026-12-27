//go:build inside

// What the program ffmpeg does with a command line that only copies video and sound and turns subtitles
// into another kind, on top of ffmpeg's libraries. Which streams are taken, and what becomes of their
// times, follows fftools of ffmpeg 9.1 (LGPL 2.1 or later) step by step, so that both make the same file.
//
// Nothing here ends the process, and nothing is kept between runs.
#include "film.h"

#include <errno.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <libavcodec/avcodec.h>
#include <libavformat/avformat.h>
#include <libavutil/avstring.h>
#include <libavutil/avutil.h>
#include <libavutil/intreadwrite.h>
#include <libavutil/mathematics.h>
#include <libavutil/mem.h>
#include <libavutil/opt.h>
#include <libavutil/parseutils.h>
#include <libavutil/time.h>

#define NONE AV_NOPTS_VALUE
#define MAX_TEXT (1024 * 1024) // of one subtitle, as in ffmpeg

static const int64_t jump_limit = 10LL * AV_TIME_BASE;          // a clock that is off by more starts anew
static const int64_t wrong_limit = 3600LL * 30 * AV_TIME_BASE; // and by this much, where that can't be, is an error

// ---- messages

// ffmpeg has one place for the messages of the whole process. A run stays on the thread that called
// film_make: nothing here starts another, and every decoder is told to use one. So the run a message
// belongs to is the one of its thread.
static _Thread_local film *now;

static void put(film *f, const char *s) { film_write(f->to, FILM_ERRS, (uint8_t *)s, (int)strlen(s)); }

static void said(void *from, int level, const char *fmt, va_list args) {
	film *f = now;
	if (!f)
		return;
	if (level >= 0)
		level &= 0xff;
	if (level > f->level && level != AV_LOG_PANIC)
		return;
	char line[1024];
	av_log_format_line2(from, level, fmt, args, line, sizeof line, &f->fresh);
	for (char *c = line; *c; c++)
		if ((uint8_t)*c < 0x08 || (*c > 0x0d && (uint8_t)*c < 0x20))
			*c = '?';
	size_t n = strlen(line);
	if (level == AV_LOG_PANIC) {
		// A check inside the libraries failed, and the next thing they do is abort(). That may end a program
		// of its own, but not an app: leave now. What this run had is lost, and only that.
		put(f, line);
		longjmp(f->broken, 1);
	}
	if (f->fresh && n && line[n - 1] != '\r' && !strcmp(line, f->before)) {
		f->repeated++;
		return;
	}
	if (f->repeated) {
		char again[64];
		snprintf(again, sizeof again, "    Last message repeated %d times\n", f->repeated);
		f->repeated = 0;
		put(f, again);
	}
	memcpy(f->before, line, n + 1);
	put(f, line);
}

static void listen(void) { av_log_set_callback(said); }

#define tell(level, ...) av_log(NULL, level, __VA_ARGS__)

static int stopped(void *p) { return atomic_load(&((film *)p)->stop); }

void film_stop(film *f) { atomic_store(&f->stop, 1); }

const char *film_version(void) { return av_version_info(); }

int film_reads(const char *format) { return av_find_input_format(format) != NULL; }

// ---- what a run has open

// lane is a stream of an input.
typedef struct {
	AVStream *st;
	AVCodecParameters *par;
	int used, wrapped, seen;
	int64_t dts, next; // of its last packet and the one after, in AV_TIME_BASE
} lane;

typedef struct {
	AVFormatContext *fc;
	AVIOContext *own;
	lane *lanes;
	int n, done;
	int64_t said;   // -itsoffset
	int64_t offset; // what is added to all times
	int64_t start;
	int64_t jumped, last; // where the clock started anew
	int64_t at;           // how far it is read
} input;

// output is a stream of the file being made.
typedef struct {
	AVStream *st;
	lane *from;
	input *file;
	AVCodecContext *dec, *enc; // for subtitles that become another kind
	int started;
	int64_t last, sound; // the time of the last packet, and what av_rescale_delta keeps
	int64_t count;
	int read, broken; // subtitles that could be read, and those that couldn't
} output;

typedef struct {
	film *f;
	input *in;
	AVFormatContext *fc;
	AVIOContext *own;
	AVDictionary *muxing;
	output *outs;
	int n, header;
	AVPacket *read, *write;
	uint8_t *text;
	int64_t began, told, at;
} work;

static int read_own(void *p, uint8_t *b, int n) {
	film *f = p;
	if (stopped(f))
		return AVERROR_EXIT;
	int got = film_read(f->to, b, n);
	return got > 0 ? got : got == 0 ? AVERROR_EOF : AVERROR(EIO);
}

static int write_own(void *p, const uint8_t *b, int n) {
	film *f = p;
	if (stopped(f))
		return AVERROR_EXIT;
	return film_write(f->to, FILM_OUT, (uint8_t *)b, n) < 0 ? AVERROR(EPIPE) : n;
}

static void close_own(AVIOContext **pb) {
	if (*pb)
		av_freep(&(*pb)->buffer);
	avio_context_free(pb);
}

static AVIOContext *open_own(film *f, int writes) {
	uint8_t *b = av_malloc(32768);
	AVIOContext *pb = b ? avio_alloc_context(b, 32768, writes, f, writes ? NULL : read_own, writes ? write_own : NULL, NULL) : NULL;
	if (!pb)
		av_free(b);
	else
		pb->seekable = 0;
	return pb;
}

// ---- inputs

static int unknown_options(AVDictionary *left) {
	const AVDictionaryEntry *e = av_dict_iterate(left, NULL);
	if (!e)
		return 0;
	tell(AV_LOG_FATAL, "Option %s not found.\n", e->key);
	return AVERROR_OPTION_NOT_FOUND;
}

static int open_input(work *w, int i) {
	film *f = w->f;
	film_source *s = &f->in[i];
	input *in = &w->in[i];
	const AVInputFormat *format = NULL;
	AVDictionary *options = NULL;
	int r;

	if (s->offset && (r = av_parse_time(&in->said, s->offset, 1)) < 0) {
		tell(AV_LOG_ERROR, "Invalid duration for option itsoffset: %s\n", s->offset);
		return r;
	}
	if (s->format && !(format = av_find_input_format(s->format))) {
		tell(AV_LOG_FATAL, "Unknown input format: '%s'\n", s->format);
		return AVERROR(EINVAL);
	}
	if (!(in->fc = avformat_alloc_context()))
		return AVERROR(ENOMEM);
	in->fc->flags |= AVFMT_FLAG_NONBLOCK;
	in->fc->interrupt_callback = (AVIOInterruptCB){stopped, f};
	if (s->own) {
		if (!(in->own = open_own(f, 0)))
			return AVERROR(ENOMEM);
		in->fc->pb = in->own;
	}
	// Whatever a file names, only files are opened. A pipe would be a handle of the whole program.
	av_dict_set(&options, "protocol_whitelist", "file", 0);
	av_dict_set(&options, "scan_all_pmts", "1", 0);
	if (s->safe)
		av_dict_set(&options, "safe", s->safe, 0);
	if ((r = avformat_open_input(&in->fc, s->url, format, &options)) < 0) {
		av_dict_free(&options);
		tell(AV_LOG_ERROR, "Error opening input: %s\n", av_err2str(r));
		return r;
	}
	av_dict_set(&options, "scan_all_pmts", NULL, 0);
	r = unknown_options(options);
	av_dict_free(&options);
	if (r < 0)
		return r;
	if ((r = avformat_find_stream_info(in->fc, NULL)) < 0) {
		tell(AV_LOG_FATAL, "could not find codec parameters\n");
		if (!in->fc->nb_streams || r == AVERROR_EXIT)
			return r;
	}

	in->start = in->fc->start_time;
	in->offset = av_sat_sub64(in->said, in->start == NONE ? 0 : in->start);
	in->last = NONE;
	in->at = INT64_MIN;
	if (!(in->lanes = av_calloc(FFMAX(in->fc->nb_streams, 1), sizeof *in->lanes)))
		return AVERROR(ENOMEM);
	in->n = in->fc->nb_streams;
	for (int j = 0; j < in->n; j++) {
		lane *l = &in->lanes[j];
		AVStream *st = l->st = in->fc->streams[j];
		AVCodecParameters *par = st->codecpar;
		st->discard = AVDISCARD_ALL;
		l->next = NONE;
		if (par->codec_type == AVMEDIA_TYPE_AUDIO && par->ch_layout.order == AV_CHANNEL_ORDER_UNSPEC)
			av_channel_layout_default(&par->ch_layout, par->ch_layout.nb_channels);
		if (!(l->par = avcodec_parameters_alloc()))
			return AVERROR(ENOMEM);
		if ((r = avcodec_parameters_copy(l->par, par)) < 0)
			return r;
		if (st->sample_aspect_ratio.num)
			l->par->sample_aspect_ratio = st->sample_aspect_ratio;
	}
	av_dump_format(in->fc, i, s->url, 0);
	return 0;
}

// settle_starts is for when it is known which streams are used: a file starts with the first of those.
static void settle_starts(work *w) {
	for (int i = 0; i < w->f->ins; i++) {
		input *in = &w->in[i];
		int64_t first = INT64_MAX;
		in->done = 1;
		for (int j = 0; j < in->n; j++) {
			lane *l = &in->lanes[j];
			if (!l->used)
				continue;
			in->done = 0;
			if (l->st->start_time != NONE)
				first = FFMIN(first, av_rescale_q(l->st->start_time, l->st->time_base, AV_TIME_BASE_Q));
		}
		if (in->start != NONE && in->fc->iformat->flags & AVFMT_TS_DISCONT && first != in->start && first != INT64_MAX) {
			in->offset = av_sat_add64(in->said, -FFMAX(in->start, first));
			in->start = first;
		}
		for (int j = 0; j < in->fc->nb_programs; j++) {
			AVProgram *p = in->fc->programs[j];
			p->discard = AVDISCARD_ALL;
			for (int k = 0; k < p->nb_stream_indexes; k++)
				if (p->stream_index[k] < in->n && in->lanes[p->stream_index[k]].used)
					p->discard = AVDISCARD_DEFAULT;
		}
	}
}

// ---- which streams

// chosen is the last thing said about a stream, or NULL.
static int chosen(work *w, film_choice *c, int n, AVStream *st, const char **value) {
	*value = NULL;
	for (int i = 0; i < n; i++) {
		int r = avformat_match_stream_specifier(w->fc, st, c[i].streams);
		if (r < 0)
			return r;
		if (r > 0)
			*value = c[i].value;
	}
	return 0;
}


static int is_kind(enum AVCodecID id, int kind) {
	const AVCodecDescriptor *d = avcodec_descriptor_get(id);
	return d && d->props & kind;
}

// copy_stream makes an output like its input.
static int copy_stream(work *w, output *o, uint32_t tag) {
	AVStream *from = o->from->st, *st = o->st;
	AVCodecParameters *par = st->codecpar;
	int r = avcodec_parameters_copy(par, o->from->par);
	if (r < 0)
		return r;
	if (!tag) { // the input's, unless this kind of file has another name for it
		const struct AVCodecTag *const *known = w->fc->oformat->codec_tag;
		unsigned other;
		if (!known || av_codec_get_id(known, par->codec_tag) == par->codec_id || !av_codec_get_tag2(known, par->codec_id, &other))
			tag = par->codec_tag;
	}
	par->codec_tag = tag;
	st->avg_frame_rate = from->avg_frame_rate;
	st->time_base = av_add_q(from->time_base, (AVRational){0, 1});
	if (par->codec_id == AV_CODEC_ID_AC3 ||
		par->codec_id == AV_CODEC_ID_MP3 && (par->block_align == 1 || par->block_align == 1152 || par->block_align == 576))
		par->block_align = 0;
	if (par->codec_type == AVMEDIA_TYPE_VIDEO) {
		if (from->sample_aspect_ratio.num)
			par->sample_aspect_ratio = from->sample_aspect_ratio;
		st->sample_aspect_ratio = par->sample_aspect_ratio;
		st->r_frame_rate = from->r_frame_rate;
	}
	return 0;
}

// turn_text opens what it takes to make subtitles of another kind.
static int turn_text(work *w, output *o, const AVCodec *codec, uint32_t tag) {
	AVCodecParameters *par = o->from->par;
	const int both = AV_CODEC_PROP_TEXT_SUB | AV_CODEC_PROP_BITMAP_SUB;
	int r;
	const AVCodec *reads = avcodec_find_decoder(par->codec_id);
	if (!reads) {
		tell(AV_LOG_ERROR, "Decoding requested, but no decoder found for: %s\n", avcodec_get_name(par->codec_id));
		return AVERROR(EINVAL);
	}
	if (is_kind(par->codec_id, both) && !is_kind(par->codec_id, AV_CODEC_PROP_TEXT_SUB) || !is_kind(codec->id, AV_CODEC_PROP_TEXT_SUB)) {
		tell(AV_LOG_ERROR, "Subtitle encoding currently only possible from text to text\n");
		return AVERROR(EINVAL);
	}
	if (!(o->dec = avcodec_alloc_context3(reads)) || !(o->enc = avcodec_alloc_context3(codec)))
		return AVERROR(ENOMEM);
	if ((r = avcodec_parameters_to_context(o->dec, par)) < 0)
		return r;
	o->dec->pkt_timebase = o->from->st->time_base;
	o->dec->thread_count = o->enc->thread_count = 1;
	if ((r = avcodec_open2(o->dec, reads, NULL)) < 0) {
		tell(AV_LOG_ERROR, "Error while opening decoder: %s\n", av_err2str(r));
		return r;
	}
	o->enc->time_base = AV_TIME_BASE_Q;
	o->enc->width = par->width;
	o->enc->height = par->height;
	if (tag)
		o->enc->codec_tag = tag;
	if (w->fc->oformat->flags & AVFMT_GLOBALHEADER)
		o->enc->flags |= AV_CODEC_FLAG_GLOBAL_HEADER;
	if (o->dec->subtitle_header) { // it is read as a string, so one more byte
		if (!(o->enc->subtitle_header = av_mallocz(o->dec->subtitle_header_size + 1)))
			return AVERROR(ENOMEM);
		memcpy(o->enc->subtitle_header, o->dec->subtitle_header, o->dec->subtitle_header_size);
		o->enc->subtitle_header_size = o->dec->subtitle_header_size;
	}
	if ((r = avcodec_open2(o->enc, codec, NULL)) < 0) {
		tell(AV_LOG_ERROR, "Error while opening encoder: %s\n", av_err2str(r));
		return r;
	}
	o->st->time_base = AV_TIME_BASE_Q;
	char *name = av_asprintf("%s %s", LIBAVCODEC_IDENT, codec->name);
	if (name)
		av_dict_set(&o->st->metadata, "encoder", name, AV_DICT_DONT_STRDUP_VAL);
	return avcodec_parameters_from_context(o->st->codecpar, o->enc);
}

static const AVCodec *encoder_named(const char *name) {
	const AVCodec *c = avcodec_find_encoder_by_name(name);
	const AVCodecDescriptor *d = c ? NULL : avcodec_descriptor_get_by_name(name);
	return d ? avcodec_find_encoder(d->id) : c;
}

static int add_stream(work *w, input *in, lane *l) {
	film *f = w->f;
	enum AVMediaType type = l->par->codec_type;
	const char *name, *mark;
	const AVCodec *codec = NULL;
	uint32_t tag = 0;
	int r;

	output *more = av_realloc_array(w->outs, w->n + 1, sizeof *more);
	if (!more)
		return AVERROR(ENOMEM);
	w->outs = more;
	output *o = &more[w->n];
	*o = (output){.from = l, .file = in, .last = NONE};
	if (!(o->st = avformat_new_stream(w->fc, NULL)))
		return AVERROR(ENOMEM);
	w->n++;
	o->st->codecpar->codec_type = type;
	if (type == AVMEDIA_TYPE_VIDEO)
		o->st->disposition = l->st->disposition & AV_DISPOSITION_ATTACHED_PIC;

	if ((r = chosen(w, f->codecs, f->codec_count, o->st, &name)) < 0 || (r = chosen(w, f->tags, f->tag_count, o->st, &mark)) < 0)
		return r;
	if (mark) {
		char *end;
		tag = strtol(mark, &end, 0);
		if (*end) {
			uint8_t b[4] = {0};
			memcpy(b, mark, FFMIN(sizeof b, strlen(mark)));
			tag = AV_RL32(b);
		}
	}
	const char *what = av_get_media_type_string(type);
	if (!name && (type == AVMEDIA_TYPE_VIDEO || type == AVMEDIA_TYPE_AUDIO || type == AVMEDIA_TYPE_SUBTITLE)) {
		enum AVCodecID id = av_guess_codec(w->fc->oformat, NULL, w->fc->url, NULL, type);
		if (!(codec = avcodec_find_encoder(id))) {
			tell(AV_LOG_FATAL, "Automatic encoder selection failed for %s in %s (codec %s). Please choose an encoder manually.\n",
				what, w->fc->oformat->name, avcodec_get_name(id));
			return AVERROR_ENCODER_NOT_FOUND;
		}
	} else if (name && strcmp(name, "copy") && !(codec = encoder_named(name))) {
		tell(AV_LOG_FATAL, "Unknown encoder '%s'\n", name);
		return AVERROR_ENCODER_NOT_FOUND;
	}
	if (codec && (type != AVMEDIA_TYPE_SUBTITLE || codec->type != type)) {
		tell(AV_LOG_FATAL, "Encoder '%s' specified, but only '-codec copy' supported for %s streams\n", codec->name, what ? what : "such");
		return AVERROR(ENOSYS);
	}
	if ((r = codec ? turn_text(w, o, codec, tag) : copy_stream(w, o, tag)) < 0)
		return r;
	if (l->st->duration > 0) // a hint for who writes the file
		o->st->duration = av_rescale_q(l->st->duration, l->st->time_base, o->st->time_base);
	o->sound = NONE;
	l->used = 1;
	l->st->discard = AVDISCARD_NONE;
	return 0;
}

typedef struct {
	int file, stream, off;
} pick;

// read_map reads one -map: 0, 0:v:0, 1:a?, -0:s.
static int read_map(work *w, const char *arg, pick **picks, int *n) {
	const char *all = arg;
	char spec[128], *end;
	int less = *arg == '-', found = 0, maybe = 0;
	arg += less;
	long file = strtol(arg, &end, 0);
	if (file < 0 || file >= w->f->ins) {
		tell(AV_LOG_FATAL, "Invalid input file index: %ld.\n", file);
		return AVERROR(EINVAL);
	}
	if (*end == ':')
		end++;
	if (av_strlcpy(spec, end, sizeof spec) >= sizeof spec) {
		tell(AV_LOG_ERROR, "Invalid stream specifier: %s\n", end);
		return AVERROR(EINVAL);
	}
	size_t last = strlen(spec);
	if (last && spec[last - 1] == '?') {
		maybe = 1;
		spec[last - 1] = 0;
	}
	input *in = &w->in[file];
	if (less) {
		found = *n > 0; // ffmpeg doesn't mind one that takes nothing away
		for (int i = 0; i < *n; i++) {
			pick *p = &(*picks)[i];
			if (p->file != file)
				continue;
			int r = avformat_match_stream_specifier(in->fc, in->lanes[p->stream].st, spec);
			if (r < 0)
				return r;
			p->off |= r > 0;
		}
	} else {
		for (int i = 0; i < in->n; i++) {
			int r = avformat_match_stream_specifier(in->fc, in->lanes[i].st, spec);
			if (r < 0)
				return r;
			if (!r)
				continue;
			pick *more = av_realloc_array(*picks, *n + 1, sizeof *more);
			if (!more)
				return AVERROR(ENOMEM);
			*picks = more;
			more[(*n)++] = (pick){file, i, 0};
			found = 1;
		}
	}
	if (!found && !maybe) {
		tell(AV_LOG_FATAL, "Stream map '%s' matches no streams.\nTo ignore this, add a trailing '?' to the map.\n", all);
		return AVERROR(EINVAL);
	}
	return 0;
}

static int unwanted(film *f, enum AVMediaType type) {
	return type == AVMEDIA_TYPE_VIDEO && f->no_video || type == AVMEDIA_TYPE_AUDIO && f->no_sound ||
		type == AVMEDIA_TYPE_SUBTITLE && f->no_text || type == AVMEDIA_TYPE_DATA && f->no_data;
}

// best adds the picture with the most points, or the sound with the most channels.
static int best(work *w, enum AVMediaType type) {
	const int64_t standard = 5000000, alive = 100000000;
	input *file = NULL;
	lane *from = NULL;
	int64_t most = 0;
	if (unwanted(w->f, type) || av_guess_codec(w->fc->oformat, NULL, w->fc->url, NULL, type) == AV_CODEC_ID_NONE)
		return 0;
	for (int i = 0; i < w->f->ins; i++) {
		lane *here = NULL;
		int64_t score = 0;
		for (int j = 0; j < w->in[i].n; j++) {
			lane *l = &w->in[i].lanes[j];
			if (l->par->codec_type != type)
				continue;
			int64_t s = type == AVMEDIA_TYPE_VIDEO ? l->par->width * (int64_t)l->par->height : l->par->ch_layout.nb_channels;
			s += alive * !!(l->st->event_flags & AVSTREAM_EVENT_FLAG_NEW_PACKETS) + standard * !!(l->st->disposition & AV_DISPOSITION_DEFAULT);
			if (type == AVMEDIA_TYPE_VIDEO && l->st->disposition & AV_DISPOSITION_ATTACHED_PIC)
				s = 1;
			if (s > score) {
				score = s;
				here = l;
			}
		}
		// Being the standard one only counts within a file.
		if (here && score > 1 && here->st->disposition & AV_DISPOSITION_DEFAULT)
			score -= standard;
		if (here && score > most) {
			most = score;
			from = here;
			file = &w->in[i];
		}
	}
	return from ? add_stream(w, file, from) : 0;
}

static int first_text(work *w) {
	film *f = w->f;
	int said = 0;
	enum AVCodecID id = w->fc->oformat->subtitle_codec;
	for (int i = 0; i < f->codec_count; i++)
		said |= *f->codecs[i].streams == 's' || !*f->codecs[i].streams;
	if (f->no_text || !said && !avcodec_find_encoder(id))
		return 0;
	for (int i = 0; i < f->ins; i++)
		for (int j = 0; j < w->in[i].n; j++) {
			lane *l = &w->in[i].lanes[j];
			if (l->par->codec_type == AVMEDIA_TYPE_SUBTITLE &&
				(said || is_kind(l->par->codec_id, AV_CODEC_PROP_TEXT_SUB) && is_kind(id, AV_CODEC_PROP_TEXT_SUB)))
				return add_stream(w, &w->in[i], l);
		}
	return 0;
}

static int add_streams(work *w) {
	film *f = w->f;
	pick *picks = NULL;
	int n = 0, r = 0;
	if (!f->map_count) {
		if ((r = best(w, AVMEDIA_TYPE_VIDEO)) < 0 || (r = best(w, AVMEDIA_TYPE_AUDIO)) < 0 || (r = first_text(w)) < 0)
			return r;
	}
	for (int i = 0; i < f->map_count && r >= 0; i++)
		r = read_map(w, f->maps[i], &picks, &n);
	for (int i = 0; i < n && r >= 0; i++) {
		input *in = &w->in[picks[i].file];
		lane *l = &in->lanes[picks[i].stream];
		if (picks[i].off || unwanted(f, l->par->codec_type))
			continue;
		if (l->par->codec_type == AVMEDIA_TYPE_UNKNOWN) {
			tell(AV_LOG_FATAL, "Cannot map stream #%d:%d - unsupported type.\n", picks[i].file, picks[i].stream);
			r = AVERROR(EINVAL);
		} else {
			r = add_stream(w, in, l);
		}
	}
	av_free(picks);
	if (r >= 0 && !w->n) {
		tell(AV_LOG_ERROR, "Output file does not contain any stream\n");
		r = AVERROR(EINVAL);
	}
	return r < 0 ? r : 0;
}

// ---- the output

static void forget(AVDictionary **d, const char *const *names) {
	for (; *names; names++)
		av_dict_set(d, *names, NULL, AV_DICT_MATCH_CASE);
}

// describe copies what a film says about itself: its title, its chapters, the languages.
static int describe(work *w) {
	static const char *const brand[] = {"major_brand", "minor_version", "compatible_brands", NULL};
	static const char *const maker[] = {"creation_time", "company_name", "product_name", "product_version", NULL};
	AVFormatContext *fc = w->fc;
	for (int i = 0; i < w->f->ins; i++) {
		AVFormatContext *in = w->in[i].fc;
		if (!in->nb_chapters)
			continue;
		if (!(fc->chapters = av_calloc(in->nb_chapters, sizeof *fc->chapters)))
			return AVERROR(ENOMEM);
		for (int j = 0; j < in->nb_chapters; j++) {
			AVChapter *c = in->chapters[j], *new;
			int64_t off = av_rescale_q(-w->in[i].offset, AV_TIME_BASE_Q, c->time_base);
			if (c->end < off)
				continue;
			if (!(new = av_mallocz(sizeof *new)))
				return AVERROR(ENOMEM);
			new->id = c->id;
			new->time_base = c->time_base;
			new->start = FFMAX(0, av_sat_sub64(c->start, off));
			new->end = av_sat_sub64(c->end, off);
			av_dict_copy(&new->metadata, c->metadata, 0);
			fc->chapters[fc->nb_chapters++] = new;
		}
		break;
	}
	av_dict_copy(&fc->metadata, w->in[0].fc->metadata, AV_DICT_DONT_OVERWRITE);
	forget(&fc->metadata, maker);
	forget(&fc->metadata, brand);

	int many[AVMEDIA_TYPE_NB] = {0}, standard[AVMEDIA_TYPE_NB] = {0};
	for (int i = 0; i < w->n; i++) {
		output *o = &w->outs[i];
		int type = o->from->par->codec_type;
		av_dict_copy(&o->st->metadata, o->from->st->metadata, AV_DICT_DONT_OVERWRITE);
		forget(&o->st->metadata, brand);
		o->st->disposition = o->from->st->disposition;
		many[type]++;
		standard[type] |= o->st->disposition & AV_DISPOSITION_DEFAULT;
	}
	// Of several of a kind one has to be the standard one.
	for (int i = 0; i < w->n; i++) {
		output *o = &w->outs[i];
		int type = o->from->par->codec_type;
		if (many[type] < 2 || standard[type] || o->st->disposition & AV_DISPOSITION_ATTACHED_PIC)
			continue;
		o->st->disposition |= AV_DISPOSITION_DEFAULT;
		standard[type] = 1;
	}
	return 0;
}

static int open_file(work *w) {
	film *f = w->f;
	int r;
	if (w->fc->oformat->flags & AVFMT_NOFILE)
		return 0;
	if (f->own) {
		w->fc->pb = w->own = open_own(f, 1);
		w->fc->flags |= AVFMT_FLAG_CUSTOM_IO;
		return w->own ? 0 : AVERROR(ENOMEM);
	}
	const char *how = avio_find_protocol_name(f->out);
	if (!how || strcmp(how, "file")) {
		tell(AV_LOG_FATAL, "Error opening output %s: %s\n", f->out, av_err2str(AVERROR_PROTOCOL_NOT_FOUND));
		return AVERROR_PROTOCOL_NOT_FOUND;
	}
	if (!f->over && avio_check(f->out, 0) == 0) {
		tell(AV_LOG_FATAL, "File '%s' already exists. Exiting.\n", f->out);
		return AVERROR(EEXIST);
	}
	for (int i = 0; i < f->ins; i++)
		if (!strcmp(f->out, f->in[i].url)) {
			tell(AV_LOG_FATAL, "Output %s same as Input #%d - exiting\n", f->out, i);
			return AVERROR(EINVAL);
		}
	if ((r = avio_open2(&w->fc->pb, f->out, AVIO_FLAG_WRITE, &w->fc->interrupt_callback, NULL)) < 0)
		tell(AV_LOG_FATAL, "Error opening output %s: %s\n", f->out, av_err2str(r));
	return r;
}

static int open_output(work *w) {
	film *f = w->f;
	int r = avformat_alloc_output_context2(&w->fc, NULL, f->format, f->own ? "pipe:" : f->out);
	if (r < 0) {
		tell(AV_LOG_FATAL, "Error initializing the muxer for %s: %s\n", f->out, av_err2str(r));
		return r;
	}
	w->fc->interrupt_callback = (AVIOInterruptCB){stopped, f};
	w->fc->max_delay = AV_TIME_BASE * 7 / 10;
	if ((r = add_streams(w)) < 0 || (r = open_file(w)) < 0 || (r = describe(w)) < 0)
		return r;
	for (int i = 0; i < f->muxing_count; i++)
		av_dict_set(&w->muxing, f->muxing[i].streams, f->muxing[i].value, 0);
	if ((r = avformat_write_header(w->fc, &w->muxing)) < 0) {
		tell(AV_LOG_ERROR, "Could not write header (incorrect codec parameters ?): %s\n", av_err2str(r));
		return r;
	}
	w->header = 1;
	if ((r = unknown_options(w->muxing)) < 0)
		return r;
	av_dump_format(w->fc, 0, w->fc->url, 1);
	return 0;
}

// ---- times

static int64_t whole(int64_t t, AVRational base) { return av_rescale_q(t, base, AV_TIME_BASE_Q); }

static void shift(AVPacket *p, int64_t by) {
	by = av_rescale_q(by, AV_TIME_BASE_Q, p->time_base);
	if (p->dts != NONE)
		p->dts = av_sat_add64(p->dts, by);
	if (p->pts != NONE)
		p->pts = av_sat_add64(p->pts, by);
}

// jumps looks for a clock that starts anew, and goes on from where it was.
static void jumps(input *in, lane *l, AVPacket *p) {
	int64_t dts = av_rescale_q_rnd(p->dts, p->time_base, AV_TIME_BASE_Q, AV_ROUND_NEAR_INF | AV_ROUND_PASS_MINMAX);
	int may = in->fc->iformat->flags & AVFMT_TS_DISCONT;
	if (l->next != NONE) {
		int64_t off = av_sat_sub64(dts, l->next);
		if (may) {
			if (FFABS64U(off) > jump_limit || av_sat_add64(dts, AV_TIME_BASE / 10) < l->dts) {
				in->jumped = av_sat_sub64(in->jumped, off);
				tell(AV_LOG_WARNING, "timestamp discontinuity (stream id=%d): %" PRId64 ", new offset= %" PRId64 "\n", l->st->id, off, in->jumped);
				shift(p, av_sat_sub64(0, off));
			}
		} else {
			if (FFABS64U(off) > wrong_limit) {
				tell(AV_LOG_WARNING, "DTS %" PRId64 ", next:%" PRId64 " st:%d invalid dropping\n", p->dts, l->next, p->stream_index);
				p->dts = NONE;
			}
			if (p->pts != NONE && FFABS64U(av_sat_sub64(whole(p->pts, p->time_base), l->next)) > wrong_limit) {
				tell(AV_LOG_WARNING, "PTS %" PRId64 ", next:%" PRId64 " invalid dropping st:%d\n", p->pts, l->next, p->stream_index);
				p->pts = NONE;
			}
		}
	} else if (may && in->last != NONE) {
		int64_t off = av_sat_sub64(dts, in->last);
		if (FFABS64U(off) > jump_limit) {
			in->jumped = av_sat_sub64(in->jumped, off);
			shift(p, av_sat_sub64(0, off));
		}
	}
	if (p->dts != NONE)
		in->last = whole(p->dts, p->time_base);
}

// settle gives a packet its time in the film, and works out when the next one is due, for one that
// doesn't say.
static void settle(input *in, lane *l, AVPacket *p) {
	AVStream *st = l->st;
	p->time_base = st->time_base;
	if (!l->wrapped && in->start != NONE && st->pts_wrap_bits > 0 && st->pts_wrap_bits < 63) {
		int64_t start = av_rescale_q(in->start, AV_TIME_BASE_Q, p->time_base), turn = 1LL << st->pts_wrap_bits;
		int64_t late = av_sat_add64(start, turn / 2);
		l->wrapped = 1;
		if (p->dts != NONE && p->dts > late) {
			p->dts -= turn;
			l->wrapped = 0;
		}
		if (p->pts != NONE && p->pts > late) {
			p->pts -= turn;
			l->wrapped = 0;
		}
	}
	shift(p, in->offset);
	shift(p, in->jumped);
	enum AVMediaType type = l->par->codec_type;
	if ((type == AVMEDIA_TYPE_VIDEO || type == AVMEDIA_TYPE_AUDIO) && p->dts != NONE)
		jumps(in, l, p);

	if (!l->seen) {
		l->seen = 1;
		l->dts = 0;
		if (st->avg_frame_rate.num && st->avg_frame_rate.den)
			l->dts = -l->par->video_delay * AV_TIME_BASE / av_q2d(st->avg_frame_rate);
		if (p->pts != NONE)
			l->dts = av_sat_add64(l->dts, whole(p->pts, p->time_base));
	}
	if (l->next == NONE)
		l->next = l->dts;
	if (p->dts != NONE)
		l->next = whole(p->dts, p->time_base);
	l->dts = l->next;
	int64_t lasts = 0;
	if (type == AVMEDIA_TYPE_AUDIO && l->par->sample_rate > 0) {
		lasts = (int64_t)AV_TIME_BASE * l->par->frame_size / l->par->sample_rate;
	} else if (type == AVMEDIA_TYPE_AUDIO || type == AVMEDIA_TYPE_VIDEO && p->duration) {
		lasts = whole(p->duration, p->time_base);
	} else if (type == AVMEDIA_TYPE_VIDEO && l->par->framerate.num > 0 && l->par->framerate.den > 0) {
		int fields = 2;
		if (is_kind(l->par->codec_id, AV_CODEC_PROP_FIELDS) && av_stream_get_parser(st))
			fields = 1 + av_stream_get_parser(st)->repeat_pict;
		lasts = av_rescale_q(fields, av_inv_q(av_mul_q(l->par->framerate, (AVRational){2, 1})), AV_TIME_BASE_Q);
	}
	l->next = av_sat_add64(l->next, lasts);
	in->at = FFMAX(in->at, l->dts);
}

// ---- writing

// put_packet writes a packet, and takes it.
static int put_packet(work *w, output *o, AVPacket *p) {
	AVRational base = o->st->time_base;
	AVCodecParameters *par = o->st->codecpar;
	int loose = w->fc->oformat->flags & AVFMT_TS_NONSTRICT;
	if (par->codec_type == AVMEDIA_TYPE_AUDIO && par->sample_rate > 0 && p->dts != NONE) {
		// Where the input's clock is coarse, counting samples is more exact.
		int samples = av_get_audio_frame_duration2(par, p->size);
		if (!samples)
			samples = par->frame_size;
		p->dts = p->pts = av_rescale_delta(p->time_base, p->dts, (AVRational){1, par->sample_rate}, FFMAX(samples, 0), &o->sound, base);
		p->duration = av_rescale_q(p->duration, p->time_base, base);
	} else {
		av_packet_rescale_ts(p, p->time_base, base);
	}
	p->time_base = base;
	if (p->dts == NONE) { // a time so far off that it can't be told
		tell(AV_LOG_WARNING, "A packet of stream %d has no time, dropping it\n", o->st->index);
		av_packet_unref(p);
		return 0;
	}
	if (!(w->fc->oformat->flags & AVFMT_NOTIMESTAMPS)) {
		if (p->pts != NONE && p->dts > p->pts) {
			tell(AV_LOG_WARNING, "Invalid DTS: %" PRId64 " PTS: %" PRId64 ", replacing by guess\n", p->dts, p->pts);
			p->pts = p->dts = av_clip64(o->last, p->pts - 1, p->dts - 1) + 1;
		}
		int64_t least = o->last + !loose;
		enum AVMediaType type = par->codec_type;
		if ((type == AVMEDIA_TYPE_AUDIO || type == AVMEDIA_TYPE_VIDEO || type == AVMEDIA_TYPE_SUBTITLE) && o->last != NONE && p->dts < least) {
			tell(least - p->dts > 2 || type == AVMEDIA_TYPE_VIDEO ? AV_LOG_WARNING : AV_LOG_DEBUG,
				"Non-monotonic DTS; previous: %" PRId64 ", current: %" PRId64 "; changing to %" PRId64 ". "
				"This may result in incorrect timestamps in the output file.\n", o->last, p->dts, least);
			if (p->pts >= p->dts)
				p->pts = FFMAX(p->pts, least);
			p->dts = least;
		}
	}
	o->last = p->dts;
	o->count++;
	w->at = FFMAX(w->at, av_sat_add64(whole(p->dts, base), whole(p->duration, base)));
	p->stream_index = o->st->index;
	int r = av_interleaved_write_frame(w->fc, p);
	if (r < 0) {
		av_packet_unref(p);
		if (r != AVERROR_EXIT)
			tell(AV_LOG_ERROR, "Error submitting a packet to the muxer: %s\n", av_err2str(r));
	}
	return r;
}

static int copy_packet(work *w, output *o, const AVPacket *from) {
	AVPacket *p = w->write;
	if (!o->started && !(from->flags & AV_PKT_FLAG_KEY))
		return 0;
	int r = av_packet_ref(p, from);
	if (r < 0)
		return r;
	p->flags &= ~AV_PKT_FLAG_TRUSTED;
	if (p->dts == NONE)
		p->dts = av_rescale_q(o->from->dts, AV_TIME_BASE_Q, p->time_base);
	else if (o->st->codecpar->codec_type == AVMEDIA_TYPE_AUDIO)
		p->pts = p->dts;
	o->started = 1;
	return put_packet(w, o, p);
}

static int write_text(work *w, output *o, AVSubtitle *sub) {
	AVPacket *p = w->write;
	const AVRational ms = {1, 1000};
	int each = o->enc->codec_id == AV_CODEC_ID_ASS; // there every line is a packet of its own
	int r, n = each ? sub->num_rects : 1;
	if (sub->pts == NONE) {
		tell(AV_LOG_ERROR, "Subtitle packets must have a pts\n");
		return 0;
	}
	if (!w->text && !(w->text = av_malloc(MAX_TEXT)))
		return AVERROR(ENOMEM);
	for (int i = 0; i < n; i++) {
		AVSubtitle one = *sub;
		one.pts = av_sat_add64(one.pts, av_rescale_q(sub->start_display_time, ms, AV_TIME_BASE_Q));
		one.end_display_time -= sub->start_display_time;
		one.start_display_time = 0;
		if (each) {
			one.num_rects = 1;
			one.rects += i;
		}
		int size = avcodec_encode_subtitle(o->enc, w->text, MAX_TEXT, &one);
		if (size < 0) {
			tell(AV_LOG_FATAL, "Subtitle encoding failed\n");
			return size;
		}
		if ((r = av_new_packet(p, size)) < 0)
			return r;
		if (size)
			memcpy(p->data, w->text, size);
		p->flags |= AV_PKT_FLAG_KEY;
		p->time_base = AV_TIME_BASE_Q;
		p->pts = p->dts = sub->pts;
		p->duration = av_rescale_q(sub->end_display_time, ms, AV_TIME_BASE_Q);
		if ((r = put_packet(w, o, p)) < 0)
			return r;
	}
	return 0;
}

static int turn_packet(work *w, output *o, const AVPacket *p) {
	AVSubtitle sub;
	int got = 0, r = avcodec_decode_subtitle2(o->dec, &sub, &got, p);
	if (r < 0) {
		tell(AV_LOG_ERROR, "Error decoding subtitles: %s\n", av_err2str(r));
		o->broken++;
		return 0; // the rest may be fine
	}
	if (!got)
		return 0;
	o->read++;
	r = sub.num_rects ? write_text(w, o, &sub) : 0;
	avsubtitle_free(&sub);
	return r;
}

// report is the line that tells how far it is.
static void report(work *w, int last) {
	film *f = w->f;
	int64_t t = av_gettime_relative(), at = FFMAX(w->at, 0), size = 0;
	if (!f->stats && !last || !last && t - w->told < AV_TIME_BASE / 2)
		return;
	w->told = t;
	if (f->level < AV_LOG_INFO && f->stats != 1)
		return;
	if (w->fc->pb)
		size = FFMAX(avio_tell(w->fc->pb), 0);
	char line[256];
	double took = FFMAX(t - w->began, 1) / (double)AV_TIME_BASE, s = at / (double)AV_TIME_BASE;
	snprintf(line, sizeof line, "size=%8.0fKiB time=%02d:%02d:%02d.%02d bitrate=%6.1fkbits/s speed=%4.3gx    %c", size / 1024.0,
		(int)(at / AV_TIME_BASE / 3600), (int)(at / AV_TIME_BASE / 60 % 60), (int)(at / AV_TIME_BASE % 60), (int)(at % AV_TIME_BASE / 10000),
		s > 0 ? size * 8 / 1000.0 / s : 0, s / took, last ? '\n' : '\r');
	put(f, line);
}

// copy_all reads all inputs to the end, each time the one that is furthest behind.
static int copy_all(work *w) {
	film *f = w->f;
	int r = 0;
	settle_starts(w);
	if (!(w->read = av_packet_alloc()) || !(w->write = av_packet_alloc()))
		return AVERROR(ENOMEM);
	w->began = w->told = av_gettime_relative();
	for (;;) {
		input *in = NULL;
		for (int i = 0; i < f->ins; i++)
			if (!w->in[i].done && (!in || w->in[i].at < in->at))
				in = &w->in[i];
		if (!in)
			return 0;
		if (stopped(f))
			return AVERROR_EXIT;
		AVPacket *p = w->read;
		if ((r = av_read_frame(in->fc, p)) == AVERROR(EAGAIN)) {
			av_usleep(10000);
			continue;
		}
		if (r == AVERROR_EXIT)
			return r;
		if (r < 0) { // what is broken ends early, and what came before it is kept
			if (r != AVERROR_EOF)
				tell(AV_LOG_ERROR, "Error during demuxing: %s\n", av_err2str(r));
			in->done = 1;
			continue;
		}
		if (p->stream_index >= in->n || !in->lanes[p->stream_index].used) { // a new one, or one nobody asked for
			av_packet_unref(p);
			continue;
		}
		if (p->flags & AV_PKT_FLAG_CORRUPT)
			tell(AV_LOG_WARNING, "corrupt input packet in stream %d\n", p->stream_index);
		lane *l = &in->lanes[p->stream_index];
		settle(in, l, p);
		r = 0;
		for (int i = 0; i < w->n && r >= 0; i++)
			if (w->outs[i].from == l)
				r = w->outs[i].enc ? turn_packet(w, &w->outs[i], p) : copy_packet(w, &w->outs[i], p);
		av_packet_unref(p);
		if (r < 0)
			return r;
		report(w, 0);
	}
}

// finish writes the end. A film that broke off gets one too, as from ffmpeg, but not one that was stopped.
static int finish(work *w, int r) {
	int e = av_write_trailer(w->fc);
	if (e < 0)
		tell(AV_LOG_ERROR, "Error writing trailer: %s\n", av_err2str(e));
	report(w, 1);
	if (e >= 0 && w->own) {
		avio_flush(w->own);
		e = w->own->error;
	} else if (!w->own && !(w->fc->oformat->flags & AVFMT_NOFILE)) {
		int c = avio_closep(&w->fc->pb);
		if (c < 0)
			tell(AV_LOG_ERROR, "Error closing file: %s\n", av_err2str(c));
		e = e < 0 ? e : c;
	}
	int64_t count = 0;
	for (int i = 0; i < w->n; i++) {
		output *o = &w->outs[i];
		count += o->count;
		if (o->broken > 2 * o->read) { // ffmpeg calls it a failure when more than two of three are
			tell(AV_LOG_FATAL, "Subtitles of stream %d can't be read: %d of %d are broken\n", i, o->broken, o->broken + o->read);
			e = e < 0 ? e : AVERROR_INVALIDDATA;
		}
	}
	if (!count)
		tell(AV_LOG_WARNING, "Output file is empty, nothing was encoded\n");
	return r < 0 ? r : e;
}

static void tidy(work *w) {
	av_packet_free(&w->read);
	av_packet_free(&w->write);
	for (int i = 0; i < w->n; i++) {
		avcodec_free_context(&w->outs[i].dec);
		avcodec_free_context(&w->outs[i].enc);
	}
	av_freep(&w->outs);
	if (w->fc && !w->own && !(w->fc->oformat->flags & AVFMT_NOFILE))
		avio_closep(&w->fc->pb);
	avformat_free_context(w->fc);
	close_own(&w->own);
	av_dict_free(&w->muxing);
	av_freep(&w->text);
	for (int i = 0; w->in && i < w->f->ins; i++) {
		input *in = &w->in[i];
		for (int j = 0; j < in->n; j++)
			avcodec_parameters_free(&in->lanes[j].par);
		av_freep(&in->lanes);
		avformat_close_input(&in->fc);
		close_own(&in->own);
	}
	av_freep(&w->in);
}

static int make(work *w) {
	film *f = w->f;
	int r;
	if (!(w->in = av_calloc(FFMAX(f->ins, 1), sizeof *w->in)))
		return AVERROR(ENOMEM);
	for (int i = 0; i < f->ins; i++)
		if ((r = open_input(w, i)) < 0) {
			tell(AV_LOG_ERROR, "Error opening input file %s: %s\n", f->in[i].url, av_err2str(r));
			return r;
		}
	if (!f->out) {
		tell(AV_LOG_FATAL, "At least one output file must be specified\n");
		return AVERROR(EINVAL);
	}
	if ((r = open_output(w)) < 0) {
		tell(AV_LOG_ERROR, "Error opening output file %s: %s\n", f->out, av_err2str(r));
		return r;
	}
	r = copy_all(w);
	return r == AVERROR_EXIT || stopped(f) ? AVERROR_EXIT : finish(w, r);
}

int film_make(film *f) {
	static pthread_once_t once = PTHREAD_ONCE_INIT;
	pthread_once(&once, listen);
	work w = {.f = f};
	f->fresh = 1;
	now = f;
	int r = AVERROR_BUG;
	if (!setjmp(f->broken)) {
		r = make(&w);
		tidy(&w);
	}
	now = NULL;
	return r;
}
