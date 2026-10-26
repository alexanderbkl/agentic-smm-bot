function isValidTimeZone(timeZone: string | null | undefined): timeZone is string {
  if (!timeZone) {
    return false;
  }
  try {
    new Intl.DateTimeFormat("en-US", { timeZone });
    return true;
  } catch {
    return false;
  }
}

export function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

// Offset (ms) of `timeZone` from UTC at the given instant.
function timeZoneOffsetMs(instant: number, timeZone: string): number {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone,
    hourCycle: "h23",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  }).formatToParts(new Date(instant));
  const get = (type: string) => Number(parts.find((part) => part.type === type)?.value ?? "0");
  const asUtc = Date.UTC(get("year"), get("month") - 1, get("day"), get("hour") % 24, get("minute"), get("second"));
  return asUtc - Math.floor(instant / 1000) * 1000;
}

/**
 * Converts a `datetime-local` value ("YYYY-MM-DDTHH:mm") interpreted as wall-clock
 * time in `timeZone` into an ISO-8601 UTC string. Falls back to the browser's zone.
 */
export function localInputToIso(value: string, timeZone?: string | null): string | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(value);
  if (!match) {
    return null;
  }
  if (!isValidTimeZone(timeZone)) {
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? null : date.toISOString();
  }
  const [, y, mo, d, h, mi] = match.map(Number);
  const wallClock = Date.UTC(y, mo - 1, d, h, mi);
  let instant = wallClock - timeZoneOffsetMs(wallClock, timeZone);
  // A second pass settles DST transitions.
  instant = wallClock - timeZoneOffsetMs(instant, timeZone);
  return new Date(instant).toISOString();
}

/** Current time in `timeZone` formatted for a `datetime-local` input's `min`. */
export function nowAsLocalInput(timeZone?: string | null): string {
  const zone = isValidTimeZone(timeZone) ? timeZone : browserTimeZone();
  const now = Date.now();
  const shifted = new Date(now + timeZoneOffsetMs(now, zone));
  return shifted.toISOString().slice(0, 16);
}

export function formatInTimeZone(value: string | null | undefined, timeZone?: string | null, locale?: string): string {
  if (!value) {
    return "—";
  }
  try {
    return new Intl.DateTimeFormat(locale, {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone: isValidTimeZone(timeZone) ? timeZone : undefined,
    }).format(new Date(value));
  } catch {
    return value;
  }
}

export function supportedTimeZones(): string[] {
  try {
    const values = (Intl as unknown as { supportedValuesOf?: (key: string) => string[] }).supportedValuesOf?.("timeZone");
    if (values && values.length > 0) {
      return values.includes("UTC") ? values : ["UTC", ...values];
    }
  } catch {
    // ignore
  }
  return ["UTC"];
}
