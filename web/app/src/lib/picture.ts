import { ApiError, type User } from "./api";

/** Where the signed-in person's picture is; undefined without one. */
export const pictureURL = (me: { picture?: string }): string | undefined =>
  me.picture && `/api/me/picture?v=${encodeURIComponent(me.picture)}`;

/** Where anyone's picture is, for an admin. */
export const pictureOfURL = (u: { id: string; picture?: string }): string | undefined =>
  u.picture && `/api/admin/users/${encodeURIComponent(u.id)}/picture?v=${encodeURIComponent(u.picture)}`;

/** The state with the account as the server answered it. */
export const withUser = <S extends object>(user: User) => (state?: S) => state && { ...state, user };

const side = 512;

/** The middle square of a photo, small, as a JPEG: a phone's photo is over what the server takes, and what it says of
 * where it was taken stays on the device. */
export async function squarePhoto(file: Blob): Promise<Blob> {
  // Not an <img>: the page's CSP has no blob: images.
  const img = await createImageBitmap(file).catch(() => null);
  const jpeg = img && (await draw(img));
  img?.close();
  if (!jpeg) throw new ApiError(400, "not an image this browser reads", "invalid_picture");
  return jpeg;
}

function draw(img: ImageBitmap): Promise<Blob | null> {
  const from = Math.min(img.width, img.height);
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = Math.min(side, from);
  const ctx = canvas.getContext("2d")!;
  ctx.fillStyle = "#fff"; // a JPEG has no transparency
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(img, (img.width - from) / 2, (img.height - from) / 2, from, from, 0, 0, canvas.width, canvas.height);
  return new Promise((done) => canvas.toBlob(done, "image/jpeg", 0.9));
}
