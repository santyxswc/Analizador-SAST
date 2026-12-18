{{-- Rendered by ProfileController::show with bio, name and visits. --}}
@extends('layouts.app')

@section('content')
    <h1>{{ $name }}</h1>
    <div class="bio">{!! $bio !!}</div> {{-- expect: php/reflected-xss --}}
    <p>Visits: {!! $visits !!}</p>

    @if ($name)
        @include('profile.badge', ['label' => $name, 'style' => 'gold'])
    @else
        <p>{{ $bio }}</p>
    @endif
@endsection

{{-- A partial without data of its own sees the variables of this view. --}}
@include('profile.footer')
