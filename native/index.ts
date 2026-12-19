// The background task is defined before the router: a push can start the app headless, where no route file loads.
import "./src/push/questionPushTask";
import "expo-router/entry";
