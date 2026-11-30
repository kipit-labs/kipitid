import admin from "./admin.json";
import app from "./app.json";
import auth from "./auth.json";
import errors from "./errors.json";

/** The English catalog, one file per concern: the app's frame and account, signing in, the admin pages, the API's errors. */
export default { ...app, ...auth, ...admin, ...errors };
