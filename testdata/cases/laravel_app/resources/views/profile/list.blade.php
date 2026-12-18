{{-- Rendered by ProfileController::search with count, and term added by with(). --}}
<p>{{ $count }} results for {!! $term !!}</p> {{-- expect: php/reflected-xss --}}
<p>{!! $count !!} results for {{ $term }}</p>
@foreach (['a', 'b'] as $letter)
    <a href="?q={{ $term }}">{!! $letter !!}</a>
@endforeach
