<?php
// A Laravel controller: request data reaches raw SQL here and raw output in
// the Blade views it renders.

namespace App\Http\Controllers;

use App\Models\User;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;

class ProfileController extends Controller
{
    // case: request input handed to a view, which prints some of it raw
    public function show(Request $request)
    {
        return view('profile.show', [
            'bio' => $request->input('bio'),
            'name' => $request->input('name'),
            'visits' => 3,
        ]);
    }

    // case: a route parameter and a query value in raw SQL; bound values are safe
    public function search(Request $request, string $term)
    {
        $rows = DB::select("SELECT * FROM users WHERE name LIKE '%$term%'"); // expect: php/sql-injection
        $sorted = User::where('active', 1)->orderByRaw($request->query('sort'))->get(); // expect: php/sql-injection
        $exact = User::where('name', $request->input('name'))->first();
        $bound = DB::select('SELECT * FROM users WHERE name = ?', [$term]);

        return view('profile.list', ['count' => count($rows)])->with('term', $term);
    }

    // case: a numeric route parameter cannot carry SQL
    public function destroy(int $id)
    {
        DB::statement("DELETE FROM users WHERE id = $id");

        return redirect('/profiles');
    }

    // case: a property of the request object
    public function rename(Request $request)
    {
        DB::update("UPDATE users SET name = '{$request->name}' WHERE id = 1"); // expect: php/sql-injection
    }
}
