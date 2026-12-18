{{-- Included by profile.show without data: bio and name are the variables of that view. --}}
<footer>{!! $bio !!}</footer> {{-- expect: php/reflected-xss --}}
<footer>{{ $bio }} {!! $visits !!}</footer>
