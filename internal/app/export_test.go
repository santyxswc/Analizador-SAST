/*
 * @file export_test.go
 * @brief Exposes unexported helpers of the package to its external tests.
 * @author Santiago Caicedo
 */

package app

// Silenced exposes silenced to the tests.
var Silenced = silenced
