// From Plonk, MIT licence: see android/licenses/Plonk-MIT.txt.
package io.github.mynamearnav.lex.player.text;

import android.net.Uri;
import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.ParserException;
import androidx.media3.common.text.Cue;
import androidx.media3.common.util.Consumer;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.extractor.DefaultExtractorsFactory;
import androidx.media3.extractor.Extractor;
import androidx.media3.extractor.ExtractorInput;
import androidx.media3.extractor.ExtractorOutput;
import androidx.media3.extractor.ExtractorsFactory;
import androidx.media3.extractor.ForwardingExtractor;
import androidx.media3.extractor.ForwardingExtractorOutput;
import androidx.media3.extractor.ForwardingTrackOutput;
import androidx.media3.extractor.TrackOutput;
import androidx.media3.extractor.mkv.EbmlProcessor;
import androidx.media3.extractor.mkv.MatroskaExtractor;
import androidx.media3.extractor.text.CuesWithTiming;
import androidx.media3.extractor.text.DefaultSubtitleParserFactory;
import androidx.media3.extractor.text.SubtitleParser;
import androidx.media3.extractor.text.SubtitleTranscodingExtractorOutput;
import java.lang.ref.WeakReference;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.regex.Pattern;

/**
 * Reads styled (ASS and SSA) subtitles for {@link StyledView}. Media3 keeps only their basic looks.
 * Here it still times them like all others, but each cue holds the original line, to be drawn by libass.
 * One of these reads one video file and the subtitle files that go with it.
 */
@OptIn(markerClass = UnstableApi.class)
public final class StyledText implements SubtitleParser.Factory, ExtractorsFactory {
  /** What the lines of a track share: its styles, and the fonts that came with the video. */
  public record Script(byte[] header, List<Font> fonts) { }

  public record Font(String name, byte[] data) { }

  /** A line in the form libass takes it, with its times in milliseconds. */
  public record Line(Script script, long start, long duration, String text) { }

  /** Cues can only hold text, so they name their script by number. {@link #kept} keeps it alive. */
  private static final Map<Integer, WeakReference<Script>> scripts = new ConcurrentHashMap<>();
  private static final AtomicInteger last = new AtomicInteger();
  private static final char MARK = '\u0001';
  /** In bytes, for one film. */
  static final int MAX_FONTS = 24 << 20;
  private static final Pattern TAGS = Pattern.compile("\\{[^}]*\\}"), DRAWING = Pattern.compile("\\{[^}]*\\\\p[1-9]"),
      /** At the top, or at a place of its own. */
      PLACED = Pattern.compile("\\{[^}]*\\\\(an[7-9]|pos|move)");

  private final SubtitleParser.Factory others = new DefaultSubtitleParserFactory();
  private final DefaultExtractorsFactory extractors = new DefaultExtractorsFactory();
  /**
   * This file's scripts, for as long as the player has the file. Something has to use this list: the
   * release build drops fields that are only written, and the scripts would be gone soon after.
   */
  private final List<Script> kept = new CopyOnWriteArrayList<>();
  /** For a subtitle file on its own, which has no fonts in it. */
  private final List<Font> fonts;
  private long sampleTimeUs;

  public StyledText() { this(List.of()); }

  public StyledText(List<Font> fonts) { this.fonts = fonts; }

  /** The styled line in a cue, or null for any other cue. */
  public static Line line(Cue c) {
    if (c.text == null || c.text.length() == 0 || c.text.charAt(0) != MARK) return null;
    String[] p = c.text.toString().substring(1).split(",", 4);
    WeakReference<Script> r = scripts.get(Integer.parseInt(p[0]));
    Script s = r == null ? null : r.get();
    return new Line(s, Long.parseLong(p[1]), Long.parseLong(p[2]), p[3]);
  }

  /** What lines say without their styles: what is spoken, and what is written in the picture. */
  public record Words(String spoken, String written) { }

  public static Words words(List<Line> lines) {
    // Effects are often the same words several times over.
    Set<String> spoken = new LinkedHashSet<>(), written = new LinkedHashSet<>();
    for (Line l : lines) {
      String[] p = l.text.split(",", 9);
      if (p.length < 9 || DRAWING.matcher(p[8]).find()) continue;
      String s = TAGS.matcher(p[8]).replaceAll("").replace("\\N", "\n").replace("\\n", " ").replace("\\h", "\u00a0").trim();
      if (!s.isEmpty()) (PLACED.matcher(p[8]).find() ? written : spoken).add(s);
    }
    return new Words(String.join("\n", spoken), String.join("\n", written));
  }

  /** The lines without their styles. What is written in the picture goes to the top, clear of what is spoken. */
  public static List<Cue> plain(List<Line> lines) {
    Words w = words(lines);
    List<Cue> all = new ArrayList<>();
    if (!w.spoken.isEmpty()) all.add(new Cue.Builder().setText(w.spoken).build());
    if (!w.written.isEmpty()) all.add(new Cue.Builder().setText(w.written).setLine(0.05f, Cue.LINE_TYPE_FRACTION).setLineAnchor(Cue.ANCHOR_TYPE_START).build());
    return all;
  }

  private int register(Script s) {
    kept.add(s);
    scripts.values().removeIf(r -> r.get() == null);
    int id = last.incrementAndGet();
    scripts.put(id, new WeakReference<>(s));
    return id;
  }

  private static Cue cue(int id, long start, long duration, String text) {
    return new Cue.Builder().setText(MARK + String.join(",", "" + id, "" + start, "" + duration, text)).build();
  }

  // Parsing

  @Override public boolean supportsFormat(Format f) { return others.supportsFormat(f); }

  @Override public int getCueReplacementBehavior(Format f) { return others.getCueReplacementBehavior(f); }

  @Override public SubtitleParser create(Format f) { return create(f, List.of()); }

  private SubtitleParser create(Format f, List<Font> fonts) {
    if (!MimeTypes.TEXT_SSA.equals(f.sampleMimeType)) return others.create(f);
    return f.initializationData.size() < 2 ? new FileParser(f) : new TrackParser(f, fonts);
  }

  /** Lines from a Matroska video, one at a time. */
  private final class TrackParser implements SubtitleParser {
    final int id;

    TrackParser(Format f, List<Font> fonts) { id = register(new Script(header(f.initializationData.get(1)), fonts)); }

    @Override public void parse(byte[] data, int offset, int length, OutputOptions o, Consumer<CuesWithTiming> out) {
      // Media3 writes these as "Dialogue: <zero>,<duration>,<the line as it is in the file>".
      String[] p = new String(data, offset, length, StandardCharsets.UTF_8).split(",", 3);
      long duration = p.length < 3 ? -1 : time(p[1]);
      if (duration < 0) return;
      out.accept(new CuesWithTiming(List.of(cue(id, sampleTimeUs / 1000, duration, p[2])), 0, duration * 1000));
    }

    @Override public int getCueReplacementBehavior() { return Format.CUE_REPLACEMENT_BEHAVIOR_MERGE; }
  }

  /** A subtitle file, all at once. */
  private final class FileParser implements SubtitleParser {
    final Format format;

    FileParser(Format f) { format = f; }

    @Override public void parse(byte[] data, int offset, int length, OutputOptions o, Consumer<CuesWithTiming> out) {
      List<Line> lines = file(text(data, offset, length), fonts);
      if (lines == null) {
        others.create(format).parse(data, offset, length, o, out);
        return;
      }
      if (lines.isEmpty()) return;
      int id = register(lines.get(0).script);
      for (Line l : lines) out.accept(new CuesWithTiming(List.of(cue(id, l.start, l.duration, l.text)), l.start * 1000, l.duration * 1000));
    }

    @Override public int getCueReplacementBehavior() { return Format.CUE_REPLACEMENT_BEHAVIOR_MERGE; }
  }

  static byte[] header(byte[] b) {
    String s = new String(b, StandardCharsets.UTF_8).replace("\0", "");
    // libass needs this section to be there, and some files leave it out.
    if (!s.contains("[Events]")) s += "\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n";
    return s.getBytes(StandardCharsets.UTF_8);
  }

  private static String text(byte[] b, int offset, int length) {
    int first = length < 2 ? 0 : (b[offset] & 0xff) << 8 | b[offset + 1] & 0xff;
    return new String(b, offset, length, first == 0xfffe || first == 0xfeff ? StandardCharsets.UTF_16 : StandardCharsets.UTF_8);
  }

  /** The lines of a subtitle file, or null if they are laid out in an unusual way. */
  static List<Line> file(String s, List<Font> fonts) {
    StringBuilder header = new StringBuilder();
    List<String> dialogue = new ArrayList<>();
    boolean events = false;
    for (String l : s.split("\r\n|\r|\n")) {
      if (l.startsWith("[")) events = l.trim().equalsIgnoreCase("[events]");
      if (events && l.startsWith("Format:")) {
        String[] f = l.toLowerCase(Locale.ROOT).replace(" ", "").split(",");
        if (f.length < 4 || !f[1].equals("start") || !f[2].equals("end")) return null;
      }
      if (events && l.startsWith("Dialogue:")) dialogue.add(l.substring(9));
      else header.append(l).append('\n');
    }
    Script script = new Script(header(header.toString().getBytes(StandardCharsets.UTF_8)), fonts);
    List<Line> lines = new ArrayList<>();
    for (String d : dialogue) {
      String[] p = d.split(",", 4);
      if (p.length < 4) continue;
      long start = time(p[1]), end = time(p[2]);
      if (start < 0 || end <= start) continue;
      lines.add(new Line(script, start, end - start, lines.size() + "," + p[0].trim() + "," + p[3]));
    }
    return lines;
  }

  /** Milliseconds in "h:mm:ss.cc", or -1. Media3 puts a colon before the hundredths. */
  static long time(String s) {
    String[] p = s.trim().split("[:.]");
    if (p.length != 4) return -1;
    try {
      return ((Long.parseLong(p[0]) * 60 + Long.parseLong(p[1])) * 60 + Long.parseLong(p[2])) * 1000 + Long.parseLong(p[3]) * 10;
    } catch (NumberFormatException e) {
      return -1;
    }
  }

  // Reading Matroska files. Media3 skips the fonts in them, and doesn't tell a parser when a line starts.

  @Override public StyledText setSubtitleParserFactory(SubtitleParser.Factory f) {
    extractors.setSubtitleParserFactory(f);
    return this;
  }

  @Override public Extractor[] createExtractors() { return withFonts(extractors.createExtractors()); }

  @Override public Extractor[] createExtractors(Uri uri, Map<String, List<String>> headers) { return withFonts(extractors.createExtractors(uri, headers)); }

  private Extractor[] withFonts(Extractor[] all) {
    for (int i = 0; i < all.length; i++) if (all[i].getUnderlyingImplementation() instanceof MatroskaExtractor) all[i] = new Matroska(new FontReader());
    return all;
  }

  private final class Matroska extends ForwardingExtractor {
    final FontReader reader;
    SubtitleTranscodingExtractorOutput parsed;

    Matroska(FontReader r) {
      super(r);
      reader = r;
    }

    @Override public void init(ExtractorOutput out) {
      parsed = new SubtitleTranscodingExtractorOutput(out, new SubtitleParser.Factory() {
        @Override public boolean supportsFormat(Format f) { return StyledText.this.supportsFormat(f); }
        @Override public int getCueReplacementBehavior(Format f) { return StyledText.this.getCueReplacementBehavior(f); }
        @Override public SubtitleParser create(Format f) { return StyledText.this.create(f, reader.fonts); }
      });
      super.init(new ForwardingExtractorOutput(parsed) {
        @Override public TrackOutput track(int id, int type) {
          TrackOutput track = super.track(id, type);
          return type != C.TRACK_TYPE_TEXT ? track : new ForwardingTrackOutput(track) {
            @Override public void sampleMetadata(long timeUs, int flags, int size, int offset, CryptoData crypto) {
              sampleTimeUs = timeUs;
              super.sampleMetadata(timeUs, flags, size, offset, crypto);
            }
          };
        }
      });
    }

    @Override public void seek(long position, long timeUs) {
      super.seek(position, timeUs);
      if (parsed != null) parsed.resetSubtitleParsers();
    }
  }

  private static final class FontReader extends MatroskaExtractor {
    private static final int ATTACHMENTS = 0x1941A469, FILE = 0x61A7, NAME = 0x466E, TYPE = 0x4660, DATA = 0x465C;
    final List<Font> fonts = new CopyOnWriteArrayList<>();
    private String name = "", type = "";
    private byte[] data;
    private int total;

    FontReader() { super(SubtitleParser.Factory.UNSUPPORTED, FLAG_EMIT_RAW_SUBTITLE_DATA); }

    @Override protected int getElementType(int id) {
      return switch (id) {
        case ATTACHMENTS, FILE -> EbmlProcessor.ELEMENT_TYPE_MASTER;
        case NAME, TYPE -> EbmlProcessor.ELEMENT_TYPE_STRING;
        case DATA -> EbmlProcessor.ELEMENT_TYPE_BINARY;
        default -> super.getElementType(id);
      };
    }

    @Override protected boolean isLevel1Element(int id) { return id == ATTACHMENTS || super.isLevel1Element(id); }

    @Override protected void startMasterElement(int id, long position, long size) throws ParserException {
      if (id == FILE) {
        name = type = "";
        data = null;
      } else {
        super.startMasterElement(id, position, size);
      }
    }

    @Override protected void stringElement(int id, String value) throws ParserException {
      if (id == NAME) name = value;
      else if (id == TYPE) type = value;
      else super.stringElement(id, value);
    }

    @Override protected void binaryElement(int id, int size, ExtractorInput in) throws java.io.IOException {
      if (id != DATA) {
        super.binaryElement(id, size, in);
      } else if (isFont(name, type) && size <= MAX_FONTS - total) {
        byte[] read = new byte[size];
        in.readFully(read, 0, size);
        data = read;
      } else {
        in.skipFully(size);
      }
    }

    @Override protected void endMasterElement(int id) throws ParserException {
      if (id != FILE) {
        super.endMasterElement(id);
        return;
      }
      String font = name;
      if (data != null && fonts.stream().noneMatch(f -> f.name.equals(font))) {
        fonts.add(new Font(name, data));
        total += data.length;
      }
      data = null;
    }
  }

  static boolean isFont(String name, String type) {
    String n = name.toLowerCase(Locale.ROOT), t = type.toLowerCase(Locale.ROOT);
    return t.contains("font") || t.contains("opentype") || n.endsWith(".ttf") || n.endsWith(".otf") || n.endsWith(".ttc") || n.endsWith(".otc");
  }
}
