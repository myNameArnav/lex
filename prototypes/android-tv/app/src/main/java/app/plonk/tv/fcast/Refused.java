package app.plonk.tv.fcast;

/** A message that can't be carried out. {@link #kind} is an FCast.V4.ErrorKind. */
public final class Refused extends Exception {
  public final int kind;

  public Refused(int kind) {
    super(FCast.V4.ErrorKind.name(kind), null, false, false);
    this.kind = kind;
  }
}
