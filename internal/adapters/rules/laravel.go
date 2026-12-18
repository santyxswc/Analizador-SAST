/*
 * @file laravel.go
 * @brief The part of the Laravel model that the rule file format cannot express yet: views rendered with view(),
 * controller actions as entry points and the request object as a source.
 * @author Santiago Caicedo
 */

package rules

import "github.com/santyxswc/sink-php/internal/taint"

// laravelPackDir is the directory of the Laravel pack inside the embedded
// rule files.
const laravelPackDir = "laravel"

// requestClasses are the classes whose objects hold the request. Form
// requests are listed because the framework classes themselves are in the
// vendor directory, which is not scanned, so the analysis cannot see that
// one extends the other.
var requestClasses = []string{
	`illuminate\http\request`,
	`illuminate\foundation\http\formrequest`,
}

// controllerClasses are the base classes of controllers. Applications
// extend App\Http\Controllers\Controller, which the default skeleton
// derives from the framework one.
var controllerClasses = []string{
	`illuminate\routing\controller`,
	`app\http\controllers\controller`,
}

// viewDirs are the directories Laravel looks for views in.
var viewDirs = []string{"resources/views"}

// viewExtensions are the extensions of view files, in the order tried.
var viewExtensions = []string{".blade.php", ".php"}

// addLaravel adds to a model what version 1 of the rule files has no key
// for. Each of these is a candidate for the next revision of the format.
func addLaravel(m *taint.Model) {
	all := m.AllKinds()

	view := func(id string, matcher taint.Matcher) taint.Template {
		return taint.Template{
			ID: id, Matcher: matcher, NameArg: 0, DataArg: 1, With: "with",
			Dirs: viewDirs, Extensions: viewExtensions,
		}
	}
	m.Templates = append(m.Templates,
		// view('users.show', ['user' => $user])
		view("laravel.view", taint.Matcher{Kind: taint.MatchFunction, Name: "view"}),
		// View::make('users.show', [...]), by alias and by full name
		view("laravel.view.make", taint.Matcher{Kind: taint.MatchMethod, Class: "view", Name: "make"}),
		view("laravel.view.facade.make", taint.Matcher{Kind: taint.MatchMethod, Class: `illuminate\support\facades\view`, Name: "make"}),
	)
	// A template rendered from inside another one: the Blade translator
	// of the frontend writes @include and @extends as calls to this
	// function. Such a template sees the variables of the one that
	// renders it, besides the data it is given.
	include := view("laravel.blade.include", taint.Matcher{Kind: taint.MatchFunction, Name: "__blade_include"})
	include.Scope = true
	m.Templates = append(m.Templates, include)

	// Helpers that end the request by throwing.
	m.NoReturn = append(m.NoReturn, "abort", "dd")

	for _, class := range controllerClasses {
		// Route parameters arrive as the arguments of controller actions.
		m.EntryPoints = append(m.EntryPoints, taint.EntryPoint{ID: "laravel.controller." + class, Class: class, Kinds: all})
	}
	for _, class := range requestClasses {
		// $request->name reads the input value "name".
		m.ObjectSources = append(m.ObjectSources, taint.ObjectSource{ID: "laravel.request." + class, Class: class, Kinds: all})
	}
}
