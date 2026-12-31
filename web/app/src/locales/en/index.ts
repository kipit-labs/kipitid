import admin from "./admin.json";
import app from "./app.json";
import auth from "./auth.json";
import demo from "./demo.json";
import errors from "./errors.json";

/** The English catalog, one file per concern: the app's frame and account, signing in, the admin pages, the API's errors, the website's demo. */
export default { ...app, ...auth, ...admin, ...errors, ...demo };
