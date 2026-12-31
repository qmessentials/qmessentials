// Command apigw is the API gateway, the only backend the browser talks to. It
// owns user identity and sessions, decides which roles may reach which routes,
// and forwards permitted requests to the service that handles them.
package main
