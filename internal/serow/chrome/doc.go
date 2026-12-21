// Package chrome holds the shared UI chrome the app's faces ride on:
// card shells, row states, icons, floats and the tab-band geometry.
//
// Two naming shapes keep the API predictable:
//
//   - A noun returns the element it names (FaceBody, FloatShell,
//     InputFace); the caller places and styles it.
//   - A verb mounts into the current container and returns nothing
//     (FlatNote, EmptyPrompt, CardHead).
//
// A function that takes the theme and metrics leads with them, right
// after any element it decorates; element-taking helpers put the element
// first.
package chrome
